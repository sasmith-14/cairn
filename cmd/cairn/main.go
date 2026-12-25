package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/sasmith-14/cairn"
)

const usage = `usage: cairn [-dir path] <command>

  put <key> <value>   save a key
  get <key>           print its value
  del <key>           delete a key
  scan <start> <end>  print keys from start up to (not including) end
  compact             merge all SSTables into one
  stats               show what the database holds`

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
