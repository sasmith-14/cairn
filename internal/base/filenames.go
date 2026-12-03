package base

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// FileNum identifies a file in the database directory. File numbers are
// allocated from one increasing counter and never reused, so a number names
// exactly one file over the database's lifetime. That property means a cache
// entry keyed by file number can never be stale.
type FileNum uint64

func (n FileNum) String() string { return fmt.Sprintf("%06d", uint64(n)) }

// FileType is the kind of a file in the database directory.
type FileType int

// The file types. Names follow LevelDB's conventions.
const (
	FileTypeLog      FileType = iota // 000123.log: write-ahead log
	FileTypeTable                    // 000123.sst: sorted string table
	FileTypeManifest                 // MANIFEST-000123: log of version edits
	FileTypeCurrent                  // CURRENT: names the live manifest
	FileTypeLock                     // LOCK: prevents two processes opening the DB
	FileTypeTemp                     // 000123.tmp: written, synced, then renamed
)

// MakeFilename returns the file name (without directory) for a file.
func MakeFilename(t FileType, num FileNum) string {
	switch t {
	case FileTypeLog:
		return num.String() + ".log"
	case FileTypeTable:
		return num.String() + ".sst"
	case FileTypeManifest:
		return "MANIFEST-" + num.String()
	case FileTypeCurrent:
		return "CURRENT"
	case FileTypeLock:
		return "LOCK"
	case FileTypeTemp:
		return num.String() + ".tmp"
	}
	panic(fmt.Sprintf("cairn: unknown file type %d", t))
}

// MakeFilepath joins dir and the file's name.
func MakeFilepath(dir string, t FileType, num FileNum) string {
	return filepath.Join(dir, MakeFilename(t, num))
}

// ParseFilename parses a file name produced by MakeFilename. It reports false
// for names that are not Cairn files, which are left alone.
func ParseFilename(name string) (FileType, FileNum, bool) {
	switch {
	case name == "CURRENT":
		return FileTypeCurrent, 0, true
	case name == "LOCK":
		return FileTypeLock, 0, true
	case strings.HasPrefix(name, "MANIFEST-"):
		n, ok := parseNum(strings.TrimPrefix(name, "MANIFEST-"))
		return FileTypeManifest, n, ok
	}
	ext := filepath.Ext(name)
	n, ok := parseNum(strings.TrimSuffix(name, ext))
	if !ok {
		return 0, 0, false
	}
	switch ext {
	case ".log":
		return FileTypeLog, n, true
	case ".sst":
		return FileTypeTable, n, true
	case ".tmp":
		return FileTypeTemp, n, true
	}
	return 0, 0, false
}

func parseNum(s string) (FileNum, bool) {
	if s == "" {
		return 0, false
	}
	u, err := strconv.ParseUint(s, 10, 64)
	return FileNum(u), err == nil
}
