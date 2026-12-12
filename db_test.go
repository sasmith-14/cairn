package cairn

import "testing"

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
