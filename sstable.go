package cairn

import (
	"encoding/binary"
	"os"
)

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
