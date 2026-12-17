package cairn

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func mergeEntries(lists [][]entry) []entry {
	latest := map[string]entry{}
	for _, list := range lists { // oldest list first
		for _, e := range list {
			latest[e.key] = e // newer overwrites older
		}
	}

	out := make([]entry, 0, len(latest))
	for _, e := range latest {
		if !e.tombstone {
			out = append(out, e) // keep live keys only
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].key < out[j].key
	})
	return out
}

func compactSSTables(ssts []*sstable, path string) error {
	lists := make([][]entry, 0, len(ssts))
	for _, s := range ssts { // ssts is oldest-first already
		es, err := s.entries()
		if err != nil {
			return err
		}
		lists = append(lists, es)
	}
	merged := mergeEntries(lists)
	return writeSSTable(path, merged)
}

func removeOlder(dir string, id int) error {
	paths, err := filepath.Glob(filepath.Join(dir, "*.sst"))
	if err != nil {
		return err
	}
	for _, p := range paths {
		var n int
		fmt.Sscanf(filepath.Base(p), "%06d", &n)
		if n < id {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	return nil
}
