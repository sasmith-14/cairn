package cairn

import "testing"

func TestMemtablePutGetDelete(t *testing.T) {
	//run (overwrite)
	m := newMemtable(1024)
	m.put("cat", []byte("meow"), false)
	m.put("cat", []byte("purr"), false)

	//compare and complain
	val, tomb, found := m.get("cat")
	if !found || tomb || string(val) != "purr" {
		t.Fatalf("after overwrite: val=%s tomb=%v found=%v", val, tomb, found)
	}

	//run (delete)
	m.delete("cat")
	_, tomb, found = m.get("cat")

	//compare and complain
	if !found || !tomb {
		t.Fatalf("after delete: tomb=%v found=%v", tomb, found)
	}

	//run, compare and complain
	_, _, found = m.get("dog")
	if found {
		t.Fatalf("dog should not be found")
	}
}

func TestMemtableScanSize(t *testing.T) {
	m := newMemtable(16)
	m.put("fox", []byte("yip"), false)
	m.put("ant", []byte("bug"), false)
	m.put("cat", []byte("meow"), false)
	m.put("cat", []byte("purr"), false)

	got := m.scan("a", "z")
	if len(got) != 3 || got[0].key != "ant" || got[1].key != "cat" || got[2].key != "fox" {
		t.Fatalf("scan = %v", got)
	}
	if m.size != 19 || !m.full() {
		t.Fatalf("size=%d full=%v", m.size, m.full())
	}
}
