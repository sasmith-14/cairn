package cairn

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteSSTableLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "000001.sst")
	entries := []entry{
		{key: "cat", val: []byte("meow")},
		{key: "dog", tombstone: true},
		{key: "eel", val: []byte("x")},
	}
	if err := writeSSTable(path, entries); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 72 {
		t.Fatalf("size = %d, want 72", len(b))
	}
	f := b[len(b)-12:]
	if got := binary.LittleEndian.Uint32(f[0:4]); got != 41 {
		t.Fatalf("indexOffset = %d, want 41", got)
	}
	if got := binary.LittleEndian.Uint32(f[4:8]); got != 52 {
		t.Fatalf("bloomOffset = %d, want 52", got)
	}
	if got := binary.LittleEndian.Uint32(f[8:12]); got != sstMagic {
		t.Fatalf("bad magic %x", got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal(".tmp file should be gone after rename")
	}
}

func TestSSTableGet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "000001.sst")
	entries := []entry{
		{key: "cat", val: []byte("meow")},
		{key: "dog", tombstone: true},
		{key: "eel", val: []byte("x")},
	}
	if err := writeSSTable(path, entries); err != nil {
		t.Fatal(err)
	}
	s, err := openSSTable(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, tomb, ok := s.get("cat"); !ok || tomb || string(v) != "meow" {
		t.Fatalf("cat: got %q %v %v", v, tomb, ok)
	}
	if _, tomb, ok := s.get("dog"); !ok || !tomb {
		t.Fatalf("dog: want tombstone, got %v %v", tomb, ok)
	}
	if _, _, ok := s.get("zebra"); ok {
		t.Fatal("zebra should not be found")
	}
}
