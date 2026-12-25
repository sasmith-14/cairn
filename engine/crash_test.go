package cairn

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Child: runs only when the parent sets CAIRN_CRASH_DIR.
// Writes keys forever, compacts every 150 keys,
// prints "ok N" only AFTER Put returned.
func TestCrashChild(t *testing.T) {
	dir := os.Getenv("CAIRN_CRASH_DIR")
	if dir == "" {
		t.Skip("only runs as a child of TestCrashRecovery")
	}
	db, err := Open(dir)
	if err != nil {
		fmt.Println("open error:", err)
		os.Exit(1)
	}
	start, _ := strconv.Atoi(os.Getenv("CAIRN_CRASH_START"))
	for i := start; ; i++ {
		key := fmt.Sprintf("k%06d", i)
		if err := db.Put([]byte(key), []byte(strings.Repeat(key, 2000))); err != nil {
			fmt.Println("put error:", err)
			os.Exit(1)
		}
		fmt.Printf("ok %d\n", i)
		if i%150 == 149 {
			if err := db.Compact(); err != nil {
				fmt.Println("compact error:", err)
				os.Exit(1)
			}
		}
	}
}

// Runs one child from key `start`, kill -9s it after a random number of oks.
// Returns the last promised key number.
func crashRound(t *testing.T, dir string, start int) int {
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$")
	cmd.Env = append(os.Environ(),
		"CAIRN_CRASH_DIR="+dir,
		"CAIRN_CRASH_START="+strconv.Itoa(start))
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopAt := start + 50 + rand.Intn(300)
	lastOK := start - 1
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "ok ") {
			t.Fatalf("child said: %s", line)
		}
		lastOK, _ = strconv.Atoi(strings.TrimPrefix(line, "ok "))
		if lastOK >= stopAt {
			break
		}
	}
	cmd.Process.Kill() // SIGKILL: no Close, no defer
	cmd.Wait()
	return lastOK
}

// Parent: 20 rounds of write → kill -9 → reopen → check every promise.
func TestCrashRecovery(t *testing.T) {
	dir := t.TempDir()
	next := 0
	for round := 1; round <= 20; round++ {
		lastOK := crashRound(t, dir, next)

		db, err := Open(dir)
		if err != nil {
			t.Fatalf("round %d reopen: %v", round, err)
		}
		for i := 0; i <= lastOK; i++ {
			key := []byte(fmt.Sprintf("k%06d", i))
			val, err := db.Get(key)
			if err != nil || string(val) != strings.Repeat(string(key), 2000) {
				t.Fatalf("round %d lost %s (lastOK=%d): err=%v", round, key, lastOK, err)
			}
		}
		db.Close()
		t.Logf("round %2d: killed after ok %d, all %d keys ok", round, lastOK, lastOK+1)
		next = lastOK + 1
	}
}
