package cairn

import (
	"encoding/binary"
	"hash/crc32"
	"os"
)

const headerSize = 13

func replay(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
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

		offset += recLen
	}

	return offset, nil
}
