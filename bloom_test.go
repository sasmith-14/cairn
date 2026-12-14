package cairn

import (
	"fmt"
	"testing"
)

// Every added key must be found: no false negatives, ever.
func TestBloomNoFalseNegatives(t *testing.T) {
	b := newBloom(1000)
	for i := 0; i < 1000; i++ {
		b.add([]byte(fmt.Sprintf("key%d", i)))
	}
	for i := 0; i < 1000; i++ {
		k := fmt.Sprintf("key%d", i)
		if !b.mayContain([]byte(k)) {
			t.Fatalf("false negative for %s", k)
		}
	}
}

// Keys never added should mostly say "no" (about 1% wrong).
func TestBloomFalsePositiveRate(t *testing.T) {
	b := newBloom(1000)
	for i := 0; i < 1000; i++ {
		b.add([]byte(fmt.Sprintf("key%d", i)))
	}
	fp := 0
	for i := 0; i < 1000; i++ {
		if b.mayContain([]byte(fmt.Sprintf("other%d", i))) {
			fp++
		}
	}
	t.Logf("false positives: %d / 1000", fp)
	if fp > 30 {
		t.Fatalf("too many false positives: %d", fp)
	}
}
