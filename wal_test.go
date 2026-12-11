package cairn

import (
	"os"
	"path/filepath"
	"testing"
)

// test in GO = run , compare , complain(if wrong)

// checking if the appended value is same as the replay value
func TestWALRoundTrip(t *testing.T) {
	//run
	path := filepath.Join(t.TempDir(), "test.wal")

	w, err := openWAL(path, true)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	w.append(0, []byte("cat"), []byte("meow"))
	w.append(1, []byte("cat"), nil)
	w.close()

	//compare
	var got []string
	offset, err := replay(path, func(op byte, key, val []byte) {
		got = append(got, string(key)+"="+string(val))
	})

	//complain
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if offset != 36 || len(got) != 2 || got[0] != "cat=meow" || got[1] != "cat=" {
		t.Fatalf("got offset=%d records=%v", offset, got)
	}
}

// torn trail check
func TestWALTornTail(t *testing.T) {
	//run
	path := filepath.Join(t.TempDir(), "test.wal")
	w, err := openWAL(path, true)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	w.append(0, []byte("cat"), []byte("meow"))
	w.append(1, []byte("cat"), nil)
	w.append(0, []byte("fox"), []byte("yip"))
	w.close()

	os.Truncate(path, 47)

	//compare
	count := 0
	offset, err := replay(path, func(op byte, key, val []byte) {
		count++
	})

	//complain
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if offset != 36 || count != 2 || info.Size() != 36 {
		t.Fatalf("offset=%d count=%d size=%d", offset, count, info.Size())
	}
}

// missing file check
func TestWALMissingFile(t *testing.T) {
	//run
	path := filepath.Join(t.TempDir(), "nope.wal")

	//compare
	offset, err := replay(path, func(op byte, key, val []byte) {
		t.Fatalf("apply should never be called")
	})

	//complain
	if err != nil || offset != 0 {
		t.Fatalf("offset=%d err=%v", offset, err)
	}
}
