package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	cairn "github.com/sasmith-14/cairn/engine"
)

const usage = `usage: cairn [-dir path] <command>

  put <key> <value>   save a key
  get <key>           print its value
  del <key>           delete a key
  scan <start> <end>  print keys from start up to (not including) end
  compact             merge all SSTables into one
  stats               show what the database holds
  bench               measure speed (uses its own temp folder)`

func main() {
	dir := flag.String("dir", "data", "folder that holds the database")
	flag.Parse()
	if err := run(*dir, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	if args[0] == "bench" {
		return bench()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	db, err := cairn.Open(dir)
	if err != nil {
		return err
	}
	defer db.Close()

	cmd, rest := args[0], args[1:]
	switch {
	case cmd == "put" && len(rest) == 2:
		return db.Put([]byte(rest[0]), []byte(rest[1]))
	case cmd == "get" && len(rest) == 1:
		val, err := db.Get([]byte(rest[0]))
		if err != nil {
			return err
		}
		fmt.Println(string(val))
		return nil
	case cmd == "del" && len(rest) == 1:
		return db.Delete([]byte(rest[0]))
	case cmd == "scan" && len(rest) == 2:
		kvs, err := db.Scan([]byte(rest[0]), []byte(rest[1]))
		if err != nil {
			return err
		}
		for _, kv := range kvs {
			fmt.Printf("%s = %s\n", kv.Key, kv.Val)
		}
		return nil
	case cmd == "compact" && len(rest) == 0:
		return db.Compact()
	case cmd == "stats" && len(rest) == 0:
		st, err := db.Stats()
		if err != nil {
			return err
		}
		fmt.Println("keys in memory:", st.MemKeys)
		fmt.Println("sstables:      ", st.SSTables)
		fmt.Println("bytes on disk: ", st.DiskBytes)
		return nil
	}
	return fmt.Errorf("%s", usage)
}

func bench() error {
	if err := benchWrites(true, 1000); err != nil {
		return err
	}
	if err := benchWrites(false, 100000); err != nil {
		return err
	}
	return benchBloomAndCompact()
}

// benchWrites times n Puts with fsync on or off, in a fresh temp folder.
func benchWrites(sync bool, n int) error {
	dir, err := os.MkdirTemp("", "cairn-bench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := cairn.Open(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetSync(sync)

	val := []byte(strings.Repeat("v", 100))
	start := time.Now()
	for i := 0; i < n; i++ {
		if err := db.Put([]byte(fmt.Sprintf("key%08d", i)), val); err != nil {
			return err
		}
	}
	took := time.Since(start)
	fmt.Printf("fsync=%-5v  %6d puts in %8v  = %.0f puts/sec\n",
		sync, n, took.Round(time.Millisecond), float64(n)/took.Seconds())
	return nil
}

// benchBloomAndCompact writes the same 50,000 keys 4 times, looks up
// 50,000 missing keys, then compacts and compares the disk size.
func benchBloomAndCompact() error {
	dir, err := os.MkdirTemp("", "cairn-bench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := cairn.Open(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetSync(false)

	const n = 50000
	val := []byte(strings.Repeat("v", 100))
	for round := 0; round < 4; round++ {
		for i := 0; i < n; i++ {
			key := fmt.Sprintf("key%08d", i*2) // even numbers only
			if err := db.Put([]byte(key), val); err != nil {
				return err
			}
		}
	}

	for i := 0; i < n; i++ {
		key := fmt.Sprintf("key%08d", i*2+1) // odd numbers: never written
		if _, err := db.Get([]byte(key)); err != cairn.ErrNotFound {
			return fmt.Errorf("get %s: want not found, got %v", key, err)
		}
	}
	before, err := db.Stats()
	if err != nil {
		return err
	}
	fmt.Printf("bloom: skipped %d of %d table lookups = %.2f%%\n",
		before.BloomSkips, before.BloomChecks,
		100*float64(before.BloomSkips)/float64(before.BloomChecks))

	if err := db.Compact(); err != nil {
		return err
	}
	after, err := db.Stats()
	if err != nil {
		return err
	}
	fmt.Printf("compact: %d tables -> %d, %.1f MB -> %.1f MB = %.0f%% smaller\n",
		before.SSTables, after.SSTables,
		float64(before.DiskBytes)/1e6, float64(after.DiskBytes)/1e6,
		100*(1-float64(after.DiskBytes)/float64(before.DiskBytes)))
	return nil
}
