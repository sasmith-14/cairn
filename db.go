package cairn

import (
	"errors"
	"path/filepath"
)

type DB struct {
	wal *WAL
	mem *memtable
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
	return &DB{wal: w, mem: mem}, nil
}

func (db *DB) Put(key, val []byte) error {
	if err := db.wal.append(0, key, val); err != nil {
		return err
	}
	db.mem.put(string(key), val, false)
	return nil
}

func (db *DB) Delete(key []byte) error {
	if err := db.wal.append(1, key, nil); err != nil {
		return err
	}
	db.mem.delete(string(key))
	return nil
}

var ErrNotFound = errors.New("cairn: key not found")

func (db *DB) Get(key []byte) ([]byte, error) {
	val, tomb, found := db.mem.get(string(key))
	if !found || tomb {
		return nil, ErrNotFound
	}
	return val, nil
}

func (db *DB) Close() error {
	return db.wal.close()
}
