package cairn

import (
	"fmt"
	"testing"
)

func TestDBReopen(t *testing.T) {
	dir := t.TempDir()

	db, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.Put([]byte("cat"), []byte("meow"))
	db.Put([]byte("dog"), []byte("woof"))
	db.Delete([]byte("cat"))
	db.Close()

	db, err = Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()

	val, err := db.Get([]byte("dog"))
	if err != nil || string(val) != "woof" {
		t.Fatalf("dog: val=%s err=%v", val, err)
	}
	if _, err := db.Get([]byte("cat")); err != ErrNotFound {
		t.Fatalf("cat should be deleted, err=%v", err)
	}
}

func TestDBFlushAndReopen(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.mem.limit = 50 // tiny limit so flushes happen fast
	for i := 0; i < 20; i++ {
		k := fmt.Sprintf("key%02d", i)
		if err := db.Put([]byte(k), []byte("v"+k)); err != nil {
			t.Fatal(err)
		}
	}
	if len(db.ssts) == 0 {
		t.Fatal("expected at least one flush")
	}
	db.Delete([]byte("key03"))
	db.Close()

	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Logf("sst files after reopen: %d", len(db.ssts))
	for i := 0; i < 20; i++ {
		k := fmt.Sprintf("key%02d", i)
		v, err := db.Get([]byte(k))
		if i == 3 {
			if err != ErrNotFound {
				t.Fatalf("key03 should be deleted, got %q", v)
			}
			continue
		}
		if err != nil || string(v) != "v"+k {
			t.Fatalf("%s: got %q, %v", k, v, err)
		}
	}
}

func TestStats(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetSync(false)
	db.mem.limit = 100 // tiny, so it flushes often
	for i := 0; i < 50; i++ {
		if err := db.Put([]byte(fmt.Sprintf("k%03d", i)), []byte("value")); err != nil {
			t.Fatal(err)
		}
	}
	if db.wal.sync {
		t.Fatal("flush turned fsync back on")
	}
	db.Get([]byte("missing"))
	st, err := db.Stats()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", st)
	if st.SSTables != 4 || st.MemKeys != 2 || st.DiskBytes == 0 || st.BloomChecks != 4 {
		t.Fatalf("bad stats: %+v", st)
	}
}
