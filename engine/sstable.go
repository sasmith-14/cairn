package cairn

import (
	"encoding/binary"
	"errors"
	"os"
	"sort"
	"sync/atomic"
)

type sstable struct {
	data  []byte
	index []indexEntry
	bf    *bloom

	checks atomic.Uint64
	skips  atomic.Uint64
}

// encodeSSTRecord packs one entry as: kind(1) | keyLen(4) | valLen(4) | key | val
func encodeSSTRecord(e entry) []byte {
	buf := make([]byte, 9+len(e.key)+len(e.val))
	if e.tombstone {
		buf[0] = 1
	}
	binary.LittleEndian.PutUint32(buf[1:5], uint32(len(e.key)))
	binary.LittleEndian.PutUint32(buf[5:9], uint32(len(e.val)))
	copy(buf[9:], e.key)
	copy(buf[9+len(e.key):], e.val)
	return buf
}

const indexEvery = 16

type indexEntry struct {
	key    string
	offset uint32
}

// buildData packs all entries back to back, filling the index and bloom as it goes.
func buildData(entries []entry, bf *bloom) ([]byte, []indexEntry) {
	var data []byte
	var index []indexEntry
	for i, e := range entries {
		if i%indexEvery == 0 {
			index = append(index, indexEntry{key: e.key, offset: uint32(len(data))})
		}
		bf.add([]byte(e.key))
		data = append(data, encodeSSTRecord(e)...)
	}
	return data, index
}

// encodeIndex packs each index entry as: keyLen(4) | key | offset(4)
func encodeIndex(index []indexEntry) []byte {
	var out []byte
	for _, ie := range index {
		buf := make([]byte, 4+len(ie.key)+4)
		binary.LittleEndian.PutUint32(buf[0:4], uint32(len(ie.key)))
		copy(buf[4:], ie.key)
		binary.LittleEndian.PutUint32(buf[4+len(ie.key):], ie.offset)
		out = append(out, buf...)
	}
	return out
}

const sstMagic uint32 = 0xCA1124

// buildSSTable returns the full file bytes: data | index | bloom | footer
func buildSSTable(entries []entry) []byte {
	bf := newBloom(len(entries))
	data, index := buildData(entries, bf)
	idx := encodeIndex(index)

	footer := make([]byte, 12)
	binary.LittleEndian.PutUint32(footer[0:4], uint32(len(data)))
	binary.LittleEndian.PutUint32(footer[4:8], uint32(len(data)+len(idx)))
	binary.LittleEndian.PutUint32(footer[8:12], sstMagic)

	out := append(data, idx...)
	out = append(out, bf.bits...)
	return append(out, footer...)
}

// writeSSTable saves entries to path atomically: temp file, fsync, rename.
func writeSSTable(path string, entries []entry) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(buildSSTable(entries)); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var errBadSSTable = errors.New("cairn: bad sstable")

// decodeIndex reverses encodeIndex: keyLen(4) | key | offset(4), repeated.
func decodeIndex(b []byte) ([]indexEntry, error) {
	var out []indexEntry
	pos := 0
	for pos < len(b) {
		if pos+4 > len(b) {
			return nil, errBadSSTable
		}
		kl := int(binary.LittleEndian.Uint32(b[pos : pos+4]))
		pos += 4
		if pos+kl+4 > len(b) {
			return nil, errBadSSTable
		}
		key := string(b[pos : pos+kl])
		pos += kl
		off := binary.LittleEndian.Uint32(b[pos : pos+4])
		pos += 4
		out = append(out, indexEntry{key: key, offset: off})
	}
	return out, nil
}

// openSSTable loads a file and uses the footer to split it into its parts.
func openSSTable(path string) (*sstable, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 12 {
		return nil, errBadSSTable
	}
	footerOff := uint32(len(b) - 12)
	f := b[footerOff:]
	if binary.LittleEndian.Uint32(f[8:12]) != sstMagic {
		return nil, errBadSSTable
	}
	indexOff := binary.LittleEndian.Uint32(f[0:4])
	bloomOff := binary.LittleEndian.Uint32(f[4:8])
	if indexOff > bloomOff || bloomOff > footerOff {
		return nil, errBadSSTable
	}
	index, err := decodeIndex(b[indexOff:bloomOff])
	if err != nil {
		return nil, err
	}
	return &sstable{
		data:  b[:indexOff],
		index: index,
		bf:    &bloom{bits: b[bloomOff:footerOff], k: 7},
	}, nil
}

// get looks up key in this table. found=false means the table has no record of it.
func (s *sstable) get(key string) (val []byte, tombstone bool, found bool) {
	s.checks.Add(1)
	if !s.bf.mayContain([]byte(key)) {
		s.skips.Add(1)
		return nil, false, false
	}
	i := sort.Search(len(s.index), func(i int) bool {
		return s.index[i].key > key
	}) - 1
	if i < 0 {
		return nil, false, false
	}
	pos := int(s.index[i].offset)

	for n := 0; n < indexEvery && pos < len(s.data); n++ {
		if pos+9 > len(s.data) {
			return nil, false, false
		}
		kind := s.data[pos]
		kl := int(binary.LittleEndian.Uint32(s.data[pos+1 : pos+5]))
		vl := int(binary.LittleEndian.Uint32(s.data[pos+5 : pos+9]))
		pos += 9
		if pos+kl+vl > len(s.data) {
			return nil, false, false
		}
		k := string(s.data[pos : pos+kl])
		pos += kl
		if k == key {
			return s.data[pos : pos+vl], kind == 1, true
		}
		if k > key {
			return nil, false, false
		}
		pos += vl
	}
	return nil, false, false
}

func (s *sstable) entries() ([]entry, error) {
	var out []entry
	pos := 0
	for pos < len(s.data) {
		if pos+9 > len(s.data) {
			return nil, errBadSSTable
		}
		kind := s.data[pos]
		kl := int(binary.LittleEndian.Uint32(s.data[pos+1 : pos+5]))
		vl := int(binary.LittleEndian.Uint32(s.data[pos+5 : pos+9]))
		pos += 9
		if pos+kl+vl > len(s.data) {
			return nil, errBadSSTable
		}
		k := string(s.data[pos : pos+kl])
		pos += kl
		v := s.data[pos : pos+vl]
		pos += vl
		out = append(out, entry{key: k, val: v, tombstone: kind == 1})
	}
	return out, nil
}
