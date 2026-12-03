package base

import (
	"errors"
	"slices"
	"testing"
)

func TestInternalKeyOrder(t *testing.T) {
	// Sorted order: user key ascending, then newest (highest seq) first.
	want := []InternalKey{
		MakeInternalKey([]byte("a"), 9, KindSet),
		MakeInternalKey([]byte("a"), 5, KindDelete),
		MakeInternalKey([]byte("a"), 1, KindSet),
		MakeInternalKey([]byte("b"), 7, KindSet),
	}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, Compare)
	for i := range want {
		if Compare(got[i], want[i]) != 0 {
			t.Fatalf("position %d: got %s, want %s", i, got[i], want[i])
		}
	}
}

func TestSearchKeySeesOnlyVisibleVersions(t *testing.T) {
	newer := MakeInternalKey([]byte("k"), 10, KindSet)
	older := MakeInternalKey([]byte("k"), 4, KindSet)
	search := MakeSearchKey([]byte("k"), 6) // a snapshot at seq 6
	if Compare(newer, search) >= 0 {
		t.Fatal("a version newer than the snapshot must sort before the search key")
	}
	if Compare(older, search) < 0 {
		t.Fatal("the visible version must sort at or after the search key")
	}
	// A same-sequence entry of any kind must be found by the search key.
	same := MakeInternalKey([]byte("k"), 6, KindDelete)
	if Compare(same, search) < 0 {
		t.Fatal("search key must sort before every kind at its own sequence number")
	}
}

func TestEncodeDecode(t *testing.T) {
	k := MakeInternalKey([]byte("hello"), 12345, KindDelete)
	buf := make([]byte, k.Size())
	k.Encode(buf)
	d, ok := DecodeInternalKey(buf)
	if !ok || Compare(d, k) != 0 || d.SeqNum() != 12345 || d.Kind() != KindDelete {
		t.Fatalf("round trip: got %s", d)
	}
	if _, ok := DecodeInternalKey([]byte("short")); ok {
		t.Fatal("decoded a key shorter than its trailer")
	}
	if CompareEncoded(k.AppendEncoded(nil), buf) != 0 {
		t.Fatal("AppendEncoded differs from Encode")
	}
}

func TestFilenames(t *testing.T) {
	for _, tc := range []struct {
		typ FileType
		num FileNum
	}{{FileTypeLog, 7}, {FileTypeTable, 123456}, {FileTypeManifest, 3}, {FileTypeTemp, 9}, {FileTypeCurrent, 0}, {FileTypeLock, 0}} {
		name := MakeFilename(tc.typ, tc.num)
		typ, num, ok := ParseFilename(name)
		if !ok || typ != tc.typ || num != tc.num {
			t.Errorf("%s parsed as (%d, %d, %v)", name, typ, num, ok)
		}
	}
	for _, name := range []string{"", "foo.txt", "abc.sst", ".log", "MANIFEST-", "MANIFEST-x"} {
		if _, _, ok := ParseFilename(name); ok {
			t.Errorf("%q parsed as a Cairn file", name)
		}
	}
}

func TestCorruptionError(t *testing.T) {
	err := CorruptionErrorf("block %d", 3)
	if !errors.Is(err, ErrCorruption) || err.Error() != "cairn: corruption: block 3" {
		t.Fatalf("got %v", err)
	}
}
