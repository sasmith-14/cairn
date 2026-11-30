// Package cairn is an embeddable, crash-safe key-value storage engine built on
// a log-structured merge tree (LSM tree), in pure Go with no dependencies.
//
// Keys and values are arbitrary byte slices, ordered bytewise. The engine
// supports point reads and writes, atomic batches, snapshots, and
// bidirectional iterators with bounds.
//
//	db, err := cairn.Open("/path/to/db", nil)
//	if err != nil { ... }
//	defer db.Close()
//	err = db.Set([]byte("hello"), []byte("world"), cairn.Sync)
//	value, err := db.Get([]byte("hello"))
//
// # Durability
//
// A write made with Sync is durable when it returns: it survives a process
// crash and a power failure. A write made with NoSync survives a process
// crash but may be lost on power failure. After any crash, the database holds
// the result of a prefix of the acknowledged writes, including every Sync
// write: writes are never reordered or partially applied. Corrupt data is
// reported as ErrCorruption, never returned as valid. After a background I/O
// error, the database refuses further writes (ErrReadOnly) rather than risk
// losing data.
//
// These guarantees are checked by crash-simulation, fault-injection,
// model-based, metamorphic and real-process kill -9 tests; see
// docs/testing.md in the repository.
//
// # Design
//
// Writes go to a write-ahead log (with group commit) and an in-memory arena
// skiplist. Full memtables are flushed to immutable SSTables (prefix-compressed
// blocks, Bloom filters, CRC-32C on every block), which leveled compaction
// merges in the background. See docs/architecture.md in the repository.
package cairn
