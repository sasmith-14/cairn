package cairn

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type DB struct {
	mu     sync.RWMutex
	dir    string
	wal    *WAL
	mem    *memtable
	ssts   []*sstable // oldest first, newest last
	nextID int        // number for the next .sst file
}

// Stats is a snapshot of what the DB holds right now.
type Stats struct {
	MemKeys     int    // keys in the memtable
	SSTables    int    // number of .sst files
	DiskBytes   int64  // all .sst files + the WAL
	BloomChecks uint64 // times a bloom was asked
	BloomSkips  uint64 // times a bloom said NO
}

type KV struct {
	Key []byte
	Val []byte
}

func Open(dir string) (*DB, error) {
	path := filepath.Join(dir, "cairn.wal")
	mem := newMemtable(4 << 20)
	_, err := replay(path, func(op byte, key, val []byte) {
		mem.put(string(key), val, op == 1)
	})
	if err != nil {
		return nil, err
	}
	w, err := openWAL(path, true)
	if err != nil {
		return nil, err
	}
	db := &DB{dir: dir, wal: w, mem: mem, nextID: 1}
	cs, err := filepath.Glob(filepath.Join(dir, "*.c.sst"))
	if err != nil {
		return nil, err
	}
	maxC := 0
	for _, p := range cs {
		var n int
		fmt.Sscanf(filepath.Base(p), "%06d", &n)
		if n > maxC {
			maxC = n
		}
	}
	if maxC > 0 {
		if err := removeOlder(dir, maxC); err != nil {
			return nil, err
		}
	}
	names, err := filepath.Glob(filepath.Join(dir, "*.sst"))
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		t, err := openSSTable(name)
		if err != nil {
			return nil, err
		}
		db.ssts = append(db.ssts, t)
		var id int
		fmt.Sscanf(filepath.Base(name), "%d.sst", &id)
		if id >= db.nextID {
			db.nextID = id + 1
		}
	}
	return db, nil
}

func (db *DB) Put(key, val []byte) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.wal.append(0, key, val); err != nil {
		return err
	}
	db.mem.put(string(key), val, false)
	if db.mem.full() {
		return db.flush()
	}
	return nil
}

func (db *DB) Delete(key []byte) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.wal.append(1, key, nil); err != nil {
		return err
	}
	db.mem.delete(string(key))
	if db.mem.full() {
		return db.flush()
	}
	return nil
}

var ErrNotFound = errors.New("cairn: key not found")

func (db *DB) Get(key []byte) ([]byte, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	k := string(key)
	if val, tomb, found := db.mem.get(k); found {
		if tomb {
			return nil, ErrNotFound
		}
		return val, nil
	}
	for i := len(db.ssts) - 1; i >= 0; i-- {
		if val, tomb, found := db.ssts[i].get(k); found {
			if tomb {
				return nil, ErrNotFound
			}
			return val, nil
		}
	}
	return nil, ErrNotFound
}

func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.wal.close()
}

// flush writes the memtable to a new .sst file, then starts fresh.
func (db *DB) flush() error {
	path := filepath.Join(db.dir, fmt.Sprintf("%06d.sst", db.nextID))
	if err := writeSSTable(path, db.mem.entries); err != nil {
		return err
	}
	t, err := openSSTable(path)
	if err != nil {
		return err
	}
	db.ssts = append(db.ssts, t)
	db.nextID++
	db.mem = newMemtable(db.mem.limit)

	walPath := filepath.Join(db.dir, "cairn.wal")
	if err := db.wal.close(); err != nil {
		return err
	}
	if err := os.Remove(walPath); err != nil {
		return err
	}
	w, err := openWAL(walPath, db.wal.sync)
	if err != nil {
		return err
	}
	db.wal = w
	return nil
}

func (db *DB) Compact() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if len(db.ssts) < 2 {
		return nil // nothing to merge
	}
	id := db.nextID
	path := filepath.Join(db.dir, fmt.Sprintf("%06d.c.sst", id))
	if err := compactSSTables(db.ssts, path); err != nil {
		return err
	}
	s, err := openSSTable(path)
	if err != nil {
		return err
	}
	db.ssts = []*sstable{s}
	db.nextID++
	return removeOlder(db.dir, id)
}

func (db *DB) Scan(start, end []byte) ([]KV, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	lists := make([][]entry, 0, len(db.ssts)+1)
	for _, s := range db.ssts { // oldest first
		es, err := s.entries()
		if err != nil {
			return nil, err
		}
		lists = append(lists, es)
	}
	lists = append(lists, db.mem.entries) // newest LAST

	var out []KV
	for _, e := range mergeEntries(lists) {
		if e.key >= string(start) && e.key < string(end) {
			out = append(out, KV{Key: []byte(e.key), Val: e.val})
		}
	}
	return out, nil
}

func (db *DB) Stats() (Stats, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	st := Stats{MemKeys: len(db.mem.entries), SSTables: len(db.ssts)}
	for _, s := range db.ssts {
		st.BloomChecks += s.checks.Load()
		st.BloomSkips += s.skips.Load()
	}
	paths, err := filepath.Glob(filepath.Join(db.dir, "*.sst"))
	if err != nil {
		return Stats{}, err
	}
	paths = append(paths, filepath.Join(db.dir, "cairn.wal"))
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return Stats{}, err
		}
		st.DiskBytes += info.Size()
	}
	return st, nil
}

// SetSync turns the fsync after every write on or off.
// Off is fast, but a power cut can lose recent writes.
func (db *DB) SetSync(on bool) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.wal.sync = on
}
