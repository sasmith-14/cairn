package cairn

import (
	"slices"
	"sort"
)

type entry struct {
	key       string
	val       []byte
	tombstone bool
}

type memtable struct {
	entries []entry
	size    int
	limit   int
}

func newMemtable(limit int) *memtable {
	return &memtable{limit: limit}
}

func (m *memtable) find(key string) (int, bool) {
	i := sort.Search(len(m.entries), func(i int) bool {
		return m.entries[i].key >= key
	})
	found := i < len(m.entries) && m.entries[i].key == key
	return i, found
}

func (m *memtable) put(key string, val []byte, tombstone bool) {
	e := entry{key: key, val: val, tombstone: tombstone}
	i, found := m.find(key)
	if found {
		m.size -= len(m.entries[i].key) + len(m.entries[i].val)
		m.entries[i] = e
	} else {
		m.entries = slices.Insert(m.entries, i, e)
	}
	m.size += len(key) + len(val)
}

func (m *memtable) get(key string) (val []byte, tombstone bool, found bool) {
	i, ok := m.find(key)
	if !ok {
		return nil, false, false
	}
	e := m.entries[i]
	return e.val, e.tombstone, true
}

func (m *memtable) delete(key string) {
	m.put(key, nil, true)
}

func (m *memtable) scan(start, end string) []entry {
	var out []entry
	i, _ := m.find(start)
	for ; i < len(m.entries) && m.entries[i].key < end; i++ {
		out = append(out, m.entries[i])
	}
	return out
}

func (m *memtable) full() bool {
	return m.size >= m.limit
}
