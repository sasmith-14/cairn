package cairn

import (
	"path/filepath"
	"testing"
)

func TestCompact(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Put([]byte("a"), []byte("1"))
	db.Put([]byte("c"), []byte("3"))
	db.flush() // sst 1: a=1, c=3
	db.Put([]byte("a"), []byte("9"))
	db.Delete([]byte("c"))
	db.flush() // sst 2: a=9, c=tombstone

	if err := db.Compact(); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.sst"))
	if len(files) != 1 {
		t.Fatalf("want 1 sst, got %v", files)
	}
	db.Close()

	db, err = Open(dir) // reopen from disk
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	v, err := db.Get([]byte("a"))
	if err != nil || string(v) != "9" {
		t.Fatalf("a = %q, err %v, want 9", v, err)
	}
	if _, err := db.Get([]byte("c")); err != ErrNotFound {
		t.Fatalf("c: want ErrNotFound, got %v", err)
	}
}

func TestScan(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	db.Put([]byte("a"), []byte("1"))
	db.Put([]byte("b"), []byte("2"))
	db.Put([]byte("d"), []byte("4"))
	db.flush() // sst1
	db.Put([]byte("b"), []byte("7"))
	db.Delete([]byte("c"))
	db.flush() // sst2
	db.Put([]byte("c"), []byte("5"))
	db.Put([]byte("e"), []byte("9")) // memtable

	got, err := db.Scan([]byte("b"), []byte("e"))
	if err != nil {
		t.Fatal(err)
	}
	want := "b=7 c=5 d=4 "
	s := ""
	for _, kv := range got {
		s += string(kv.Key) + "=" + string(kv.Val) + " "
	}
	if s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
}
