// Package base defines the types shared by every layer of the engine:
// internal keys, sequence numbers, file names and the corruption error.
package base

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// SeqNum is a sequence number. Every write is stamped with a unique, increasing
// sequence number; a snapshot is just a sequence number, and it sees exactly
// the entries whose sequence number is <= its own. This is how Cairn provides
// MVCC without locks.
type SeqNum uint64

// SeqNumMax is the largest sequence number. The trailer packs a sequence number
// into 56 bits, leaving 8 bits for the kind.
const SeqNumMax SeqNum = 1<<56 - 1

// Kind says what an entry means.
//
// The numeric values matter. Entries with the same user key and sequence
// number sort by kind in descending order (see Compare), and a seek key uses
// KindMax so that it sorts before every real entry with the same user key and
// sequence number.
type Kind uint8

const (
	// KindDelete is a tombstone: the key was deleted at this sequence number.
	KindDelete Kind = 0
	// KindSet stores a value.
	KindSet Kind = 1

	// KindMax is the largest valid kind. It is used to build seek keys.
	KindMax = KindSet
)

func (k Kind) String() string {
	switch k {
	case KindDelete:
		return "DEL"
	case KindSet:
		return "SET"
	default:
		return fmt.Sprintf("KIND(%d)", uint8(k))
	}
}

// TrailerLen is the size of the encoded trailer that follows the user key.
const TrailerLen = 8

// MakeTrailer packs a sequence number and kind into one uint64:
// the high 56 bits are the sequence number, the low 8 bits the kind.
func MakeTrailer(seq SeqNum, kind Kind) uint64 {
	return uint64(seq)<<8 | uint64(kind)
}

// InternalKey is a user key plus its trailer. Every entry stored by the engine,
// in memtables and SSTables, is keyed by an InternalKey, so several versions of
// one user key can coexist.
type InternalKey struct {
	UserKey []byte
	Trailer uint64
}

// MakeInternalKey builds an InternalKey.
func MakeInternalKey(userKey []byte, seq SeqNum, kind Kind) InternalKey {
	return InternalKey{UserKey: userKey, Trailer: MakeTrailer(seq, kind)}
}

// MakeSearchKey returns the smallest internal key for userKey that is visible
// at sequence number seq. Seeking to it lands on the newest version of userKey
// with a sequence number <= seq, if there is one.
func MakeSearchKey(userKey []byte, seq SeqNum) InternalKey {
	return MakeInternalKey(userKey, seq, KindMax)
}

// SeqNum returns the key's sequence number.
func (k InternalKey) SeqNum() SeqNum { return SeqNum(k.Trailer >> 8) }

// Kind returns the key's kind.
func (k InternalKey) Kind() Kind { return Kind(k.Trailer & 0xff) }

// Size returns the length of the encoded key.
func (k InternalKey) Size() int { return len(k.UserKey) + TrailerLen }

// Encode writes the key to buf, which must be at least k.Size() bytes long.
// The format is the user key followed by the trailer as a little-endian uint64.
func (k InternalKey) Encode(buf []byte) {
	n := copy(buf, k.UserKey)
	binary.LittleEndian.PutUint64(buf[n:], k.Trailer)
}

// AppendEncoded appends the encoded key to dst.
func (k InternalKey) AppendEncoded(dst []byte) []byte {
	dst = append(dst, k.UserKey...)
	return binary.LittleEndian.AppendUint64(dst, k.Trailer)
}

// Clone returns a copy of the key that does not alias the original's memory.
func (k InternalKey) Clone() InternalKey {
	return InternalKey{UserKey: bytes.Clone(k.UserKey), Trailer: k.Trailer}
}

func (k InternalKey) String() string {
	return fmt.Sprintf("%q#%d,%s", k.UserKey, k.SeqNum(), k.Kind())
}

// DecodeInternalKey parses an encoded internal key. The returned key aliases
// buf. It reports false if buf is too short to hold a trailer.
func DecodeInternalKey(buf []byte) (InternalKey, bool) {
	n := len(buf) - TrailerLen
	if n < 0 {
		return InternalKey{}, false
	}
	return InternalKey{UserKey: buf[:n:n], Trailer: binary.LittleEndian.Uint64(buf[n:])}, true
}

// Compare orders internal keys: by user key ascending, then by trailer
// descending. A descending trailer puts the newest version of a user key
// first, so a forward scan meets the version a reader should see before the
// versions it shadows.
func Compare(a, b InternalKey) int {
	if c := bytes.Compare(a.UserKey, b.UserKey); c != 0 {
		return c
	}
	switch {
	case a.Trailer > b.Trailer:
		return -1
	case a.Trailer < b.Trailer:
		return 1
	default:
		return 0
	}
}

// CompareEncoded compares two encoded internal keys without decoding them
// into structs. Both must be valid encodings.
func CompareEncoded(a, b []byte) int {
	ka, _ := DecodeInternalKey(a)
	kb, _ := DecodeInternalKey(b)
	return Compare(ka, kb)
}
