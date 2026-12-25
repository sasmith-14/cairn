package cairn

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
)

const headerSize = 13

type WAL struct {
	f    *os.File
	sync bool
}

// takes the values of a write(record) and packs them together
func encodeRecord(op byte, key, val []byte) []byte {
	buf := make([]byte, headerSize+len(key)+len(val))
	buf[4] = op
	binary.LittleEndian.PutUint32(buf[5:9], uint32(len(key)))
	binary.LittleEndian.PutUint32(buf[9:13], uint32(len(val)))
	copy(buf[headerSize:], key)
	copy(buf[headerSize+len(key):], val)
	crc := crc32.ChecksumIEEE(buf[4:])
	binary.LittleEndian.PutUint32(buf[0:4], crc)
	return buf
}

// taking out a file from the disk and assigning it f
func openWAL(path string, sync bool) (*WAL, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}
	return &WAL{f: f, sync: sync}, nil
}

// writing and appending the file (this is a function on struct w)
func (w *WAL) append(op byte, key, val []byte) error {
	if _, err := w.f.Write(encodeRecord(op, key, val)); err != nil {
		return err
	}
	if w.sync {
		return w.f.Sync()
	}
	return nil
}

// close the file
func (w *WAL) close() error {
	return w.f.Close()
}

// when the wal is replayed
func replay(path string, apply func(op byte, key, val []byte)) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	offset := 0

	for {
		if len(data)-offset < headerSize {
			break
		}
		keyLen := binary.LittleEndian.Uint32(data[offset+5 : offset+9])
		valLen := binary.LittleEndian.Uint32(data[offset+9 : offset+13])
		recLen := (headerSize) + int(keyLen) + int(valLen)
		if len(data)-offset-headerSize < int(keyLen)+int(valLen) {
			break
		}
		stored := binary.LittleEndian.Uint32(data[offset : offset+4])
		computed := crc32.ChecksumIEEE(data[offset+4 : offset+recLen])
		if stored != computed {
			break
		}

		key := data[offset+headerSize : offset+headerSize+int(keyLen)]
		val := data[offset+headerSize+int(keyLen) : offset+recLen]
		op := data[offset+4]

		apply(op, key, val)

		offset += recLen
	}

	if offset < len(data) {
		if err := os.Truncate(path, int64(offset)); err != nil {
			return 0, err
		}
	}

	return offset, nil
}
