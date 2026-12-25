package cairn

import "hash/fnv"

type bloom struct {
	bits []byte
	k    int
}

func newBloom(numKeys int) *bloom {
	m := numKeys * 10
	if m < 64 {
		m = 64
	}
	return &bloom{
		bits: make([]byte, (m+7)/8),
		k:    7,
	}
}

// determining the positions we have to switch on
func (b *bloom) positions(key []byte) []uint32 {
	h := fnv.New64a()
	h.Write(key)
	sum := h.Sum64()
	h1 := uint32(sum)
	h2 := uint32(sum >> 32)
	numBits := uint32(len(b.bits) * 8)
	pos := make([]uint32, b.k)
	for i := 0; i < b.k; i++ {
		pos[i] = (h1 + uint32(i)*h2) % numBits
	}
	return pos
}

// locating the position which we have to switch on
func (b *bloom) add(key []byte) {
	for _, p := range b.positions(key) {
		//pick the box (p/8) ... OR with 1 << (p % 8) to flip the bit at position needed
		b.bits[p/8] |= 1 << (p % 8)
	}
}

// mayContain returns false only if key was definitely never added.
func (b *bloom) mayContain(key []byte) bool {
	for _, p := range b.positions(key) {
		//here we use AND for confirming 1 or 0
		if b.bits[p/8]&(1<<(p%8)) == 0 {
			return false
		}
	}
	return true
}
