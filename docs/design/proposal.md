# Cairn design proposal

Status: **Accepted, 2026-11-30.** This is the original proposal, kept as a
historical record. Decisions are recorded in [ADR 0002](../adr/0002-engine-architecture.md)
and [ADR 0003](../adr/0003-failure-policy.md); the as-built design is in
[`docs/architecture.md`](../architecture.md).

## 1. Goal and positioning

Cairn is an embeddable, crash-safe key-value store in pure Go, built on an LSM
tree. It is the same kind of system as LevelDB, RocksDB, Pebble and Badger.

Cairn cannot beat Pebble on raw speed: Pebble has a decade of tuning by a full
team. It can stand out the way experienced storage engineers judge an engine:

> **Every durability and correctness claim Cairn makes is written down
> precisely and backed by a test that tries to break it.**

In practice that means four things. A written durability contract (section 5).
A crash-testing and fault-injection harness that is a first-class part of the
codebase (section 6). Honest benchmarks that report amplification and tail
latency next to well-known engines, including where Cairn loses (section 7).
Design records that explain every trade-off (`docs/adr/`).

## 2. Research findings

### What sets serious engines apart

1. **Testing infrastructure counts for more than features.** Pebble's
   *metamorphic tests* run random operations against many configurations and
   require identical results. RocksDB runs `db_stress` crash tests
   continuously. FoundationDB and TigerBeetle are known for deterministic
   simulation testing. Jepsen added **LazyFS** (VLDB 2024), a FUSE filesystem
   that drops unsynced writes to simulate power loss. etcd and MongoDB both
   use it.
2. **Durability bugs are the norm, not the exception.** The ALICE study
   (Pillai et al., OSDI 2014) found 60 crash vulnerabilities in 11 mature
   applications, LevelDB among them. "Can Applications Recover from fsync
   Failures?" (Rebello et al., ATC 2020) found that PostgreSQL, LevelDB,
   SQLite, LMDB and Redis all mishandle fsync errors. PostgreSQL's
   "fsyncgate" fix was to stop on the first fsync failure instead of retrying.
3. **Amplification is the language of LSM design.** Every LSM decision trades
   between write, read and space amplification (the RUM conjecture,
   Athanassoulis et al., EDBT 2016). Engineers expect you to state which one
   each choice optimizes and to measure all three.
4. **Formats are specified and versioned.** On-disk formats carry magic
   numbers, version fields and checksums. Corruption is detected, never
   returned as data.
5. **Operability.** Mature engines ship inspection tools (`ldb`, `sst_dump`,
   `pebble tool`), detailed metrics and event hooks.

### Mistakes hobby LSM engines commonly make

Each item below is a test Cairn should have.

- Not fsyncing the **parent directory** after creating or renaming a file. The
  file's data is durable, but its name can vanish after a crash.
- **Retrying fsync** after it fails. On Linux a failed fsync can mark dirty
  pages clean, so a retry "succeeds" while the data is gone.
- Deleting a WAL before the SSTable that replaces it **and** the manifest edit
  recording that SSTable are both durable.
- Treating a torn WAL tail (normal after a crash) as corruption, or treating
  corruption in the middle of the log as a torn tail and silently dropping
  committed data.
- **Resurrecting deleted keys**: compaction drops a tombstone while an older
  value of that key still sits in a lower level.
- Compaction discarding versions that an open **snapshot** still needs.
- Iterators crashing because compaction deleted a file they were reading. The
  fix is reference-counted versions.
- Unbounded L0 growth with no **backpressure**, which makes read amplification
  explode.
- Using `mmap` for reads. I/O errors arrive as SIGBUS and the engine loses
  control over when I/O happens (Crotty et al., "Are You Sure You Want to Use
  MMAP in Your DBMS?", CIDR 2022).

### Platform facts that matter

- On macOS, Go's `File.Sync` calls `fcntl(F_FULLFSYNC)` rather than plain
  `fsync`, because plain `fsync` on macOS does not flush the drive's cache.
  This is correct but slow, so fsync latency on your Mac will be far higher
  than on a Linux server. Benchmarks must report the platform.
- Windows cannot fsync a directory and has different rename semantics.
  **Proposal: support Linux and macOS only, and say so.**
- Go 1.27 is current (released August 2026); Go 1.26 is the oldest supported
  release. Useful recent features: `testing.B.Loop` (1.24) for correct
  benchmarks, `testing/synctest` (1.25) for deterministic tests of
  timer-driven code, goroutine leak profiles, and `tool` directives in
  `go.mod`.

## 3. Architecture overview

```
              Set / Delete / Batch                     Get / Iterator / Snapshot
                     |                                          |
                     v                                          v
            +------------------+                     +--------------------+
            |  commit pipeline |  group commit:      |  read path: pinned |
            |  (seqnum assign) |  one fsync, many    |  Version + memtables|
            +------------------+  writers            +--------------------+
               |            |                                   |
               v            v                                   |
          +--------+   +----------+   full    +-----------+     |
          |  WAL   |   | memtable | --------> | immutable | ----+
          | (disk) |   | (arena   |  rotate   | memtables |     |
          +--------+   | skiplist)|           +-----------+     |
                       +----------+                |  flush     |
                                                   v            |
   MANIFEST (log of     +-----------------------------------------+
   VersionEdits) +      | L0: overlapping SSTables                 |
   CURRENT pointer      | L1..L6: sorted runs, non-overlapping,    |
   describe which       |         ~10x larger each level           |
   files are live  ---> |  <---- background compaction ---->      |
                        +-----------------------------------------+
                          SSTable = data blocks + index + bloom filter
                          + properties + footer, CRC32C on every block
              All file I/O goes through a VFS interface: OS, in-memory
              with crash simulation, or fault injection.
```

## 4. Component design and trade-offs

For each component: the proposal, what it is traded against, and why.

### 4.1 VFS layer: the foundation for testing

**Proposal:** all I/O goes through a small `vfs.FS` interface (Create, Open,
OpenDir, Rename, Remove, List, Lock, and so on). Three implementations:

- `vfs.Default`: the real OS.
- `vfs.MemFS`: in memory, with **crash simulation**. It tracks which bytes of
  each file and which directory entries have been synced. `CrashClone()`
  returns the state after a simulated power loss: unsynced data is dropped,
  optionally keeping a random part of it to model reordering.
- `vfs.FaultFS`: wraps another FS and injects errors (EIO on write, sync,
  rename or read; bit flips on read) by operation type, probability or
  count.

**Why:** without this, you cannot test crash safety without pulling power
cords. Pebble uses the same pattern. Cost: one extra interface call per I/O
operation, which is negligible next to a syscall.

### 4.2 Write-ahead log (WAL)

**Proposal:** LevelDB's log format. The file is a sequence of 32 KiB blocks.
Records are split into FULL, FIRST, MIDDLE and LAST fragments, and each
fragment has a 7-byte header: CRC32C (4 bytes), length (2), type (1). The
same format is reused for the MANIFEST.

- A WAL record **is** an encoded write batch:
  `[seqnum:8][count:4][op...]`. Writing a batch to the log needs no
  re-encoding.
- **Recovery modes**, chosen by option: *tolerate torn tail* (the default:
  stop at the first bad record only if nothing valid follows it) or
  *absolute consistency* (any bad record is an error). Corruption in the
  middle of the log is always reported, never skipped silently.
- CRC32C (Castagnoli) is hardware-accelerated by Go's `hash/crc32` on both
  amd64 and arm64.

**Trade-off:** fixed 32 KiB blocks waste a little space on padding. In return,
a reader can resynchronize at the next block boundary after damage and can
cleanly tell a torn tail from mid-log corruption. A simpler format,
`[len][crc][data]` repeated, cannot resynchronize.

### 4.3 Commit pipeline and group commit

**Proposal:** writers enqueue their batches. The first writer in the queue
becomes the leader: it combines queued batches, writes them to the WAL with
a single `write` call and a single fsync (if any batch asked for sync),
applies them to the memtable, publishes the new visible sequence number,
and wakes the followers. LevelDB's writer queue works this way.

**Why:** fsync costs about 0.1 to 10 ms (much more with macOS
`F_FULLFSYNC`). Paying it once per group rather than once per write
multiplies synced-write throughput. A measured group-commit speedup is a
great benchmark chart.

**Trade-off:** applying batches to the memtable one at a time, instead of
concurrently as Pebble does, is simpler and still fast. Writes are already
serialized by the WAL.

### 4.4 Memtable

**Proposal:** a skiplist stored in a single pre-allocated arena (`[]byte`,
default 64 MiB). Nodes refer to each other by `uint32` offset, not pointer.
**One writer at a time** (the commit leader); **readers never lock**. A
node's next pointers are published with atomic stores from the bottom
level up, so a reader sees either the old list or the new one.

**Why:** Go's garbage collector scans every pointer. A pointer-based skiplist
with a million nodes adds a million objects to every GC cycle. An arena with
offsets is one object containing no pointers, so the GC cost is nearly zero.
Badger and Pebble both do this. Single-writer keeps it explainable: the
fully lock-free multi-writer CAS skiplist is the hard part, and the commit
pipeline already serializes writes.

**Alternatives:** `sync.RWMutex` plus a pointer skiplist (simplest, but readers
block writers and GC cost grows with size). A B-tree (fine, but harder to make
lock-free for readers).

### 4.5 Internal keys and MVCC

**Proposal:** `internalKey = userKey + 8-byte trailer`, where
`trailer = seqnum<<8 | kind`. Kinds in v1: `Set`, `Delete`. The kind byte
leaves room for `RangeDelete` and `Merge` later. Keys sort by user key
ascending, then seqnum descending, so the newest version comes first.

A snapshot is just a sequence number: it sees only entries with
`seqnum <= snapshot`. Open snapshots are tracked in a sorted list so that
compaction knows which old versions it must keep.

### 4.6 SSTable format

**Proposal:**

```
[data block 1]...[data block N]   ~4 KiB each, prefix-compressed keys,
                                  restart point every 16 keys
[filter block]                    one Bloom filter for the whole table
[properties block]                entry counts, key range, seqnum range, ...
[index block]                     one entry per data block: separator key -> handle
[footer]                          handles of index/filter/properties,
                                  format version, magic number
Every block is followed by a 5-byte trailer: compression type (1) + CRC32C (4).
```

- **Prefix compression with restart points** (LevelDB): each key stores only
  the suffix that differs from the previous key. Restart points are full keys,
  so a lookup can binary-search them and then scan forward.
- **Index separators are shortened**: between `"apple"` and `"banana"` the
  index stores `"b"`, which keeps the index small.
- **Bloom filter at 10 bits per key** gives roughly a 1% false-positive rate,
  so a lookup for a missing key rarely touches disk.
- **Format version in the footer** from day one, so the format can change
  without breaking old files.

**Trade-offs, discussed in section 11:** compression, and Bloom vs Ribbon
filters. Ribbon filters (Dillinger & Walzer 2021, used in RocksDB) use about
30% less memory at the same false-positive rate but are more complex to build.

### 4.7 MANIFEST, versions and file lifecycle

**Proposal:** LevelDB's design.

- `MANIFEST-NNNNNN` is a log (in the WAL format) of `VersionEdit` records:
  files added (level, number, size, key range, seqnum range), files removed,
  next file number, last sequence number, and the oldest live WAL number.
- `CURRENT` names the active manifest. To switch manifests: write
  `CURRENT.tmp`, fsync it, rename it over `CURRENT`, fsync the directory.
  Rename is atomic, so a crash leaves either the old name or the new one.
- A `Version` is an immutable list of live files per level. Readers and
  iterators **pin** a Version with a reference count. A file is deleted only
  when the manifest no longer lists it **and** no pinned Version references it.

**The crash-safety ordering for a flush**, the most important sequence in
the engine:

1. Write the SSTable and fsync it.
2. fsync the directory, so the new file's name is durable.
3. Append the VersionEdit to the MANIFEST and fsync it. This is the commit
   point.
4. Only now may the old WAL be deleted.

A crash between any two steps must leave a recoverable state. Each step
gets a crash test.

### 4.8 Compaction

**Proposal: leveled compaction** (LevelDB, RocksDB and Pebble default).

- L0 holds flushed memtables, which can overlap. L1 through L6 are each one
  sorted run of non-overlapping files, each level about 10 times larger than
  the one above.
- Each level has a score: for L0, file count divided by its threshold (4);
  for other levels, size divided by target size. The highest score above 1
  is compacted next.
- Input file choice: *minimum overlap ratio* (RocksDB's default) instead of
  round-robin. It picks the file that rewrites the fewest bytes in the next
  level, a measurable write-amplification win and a good interview topic.
- Output files are split at a target size **and** where they would overlap
  too much of the level below, which caps the cost of future compactions.
- **Dynamic level sizing** (RocksDB's `level_compaction_dynamic_level_bytes`)
  sizes levels from the bottom up, keeping space amplification near 1.1x.
- Tombstones are dropped only when no older version can exist below them and
  no snapshot needs them.

**Trade-off vs tiered/universal compaction:** tiered has lower write
amplification (about the number of levels, instead of about 10 per level)
but higher read and space amplification (up to 2x space during a full
compaction). Leveled is the better default for reads and space, and the
best documented. Its weakness, write amplification, is what key-value
separation (a stretch goal) addresses.

### 4.9 Backpressure (write stalls)

**Proposal:** slow down writers once L0 has `L0SlowdownFiles` (default 12)
files or immutable memtables pile up, and stop them at `L0StopFiles` (default
24) until compaction catches up. Time spent stalled is exported as a metric.

**Why:** without backpressure, a write burst creates L0 files faster than
compaction can merge them. Every read then checks dozens of files and
latency collapses. Stalls make the cost visible and bounded.

### 4.10 Read path and caching

- `Get`: memtable, then immutable memtables (newest first), then L0 files
  (newest first, after a Bloom check), then at most one file per level from
  L1 down (found by binary search on key ranges, then a Bloom check).
- Files are read with `pread` (`ReadAt`), never `mmap`.
- **Block cache:** a sharded LRU keyed by `(fileNum, blockOffset)`, with a
  byte budget. A **table cache** caps open file descriptors. Both sit behind
  internal interfaces, so S3-FIFO (Yang et al., SOSP 2023), a simple
  scan-resistant policy, can be benchmarked against LRU later.
- **Iterators:** a merging iterator (a min-heap over memtables and levels)
  under a user iterator that hides old versions and tombstones above the
  snapshot. Lower and upper bounds let iterators skip whole files.
  **Bidirectional from the start** (`Prev`, `SeekLT`, `Last`): adding reverse
  iteration later means rewriting every iterator.

### 4.11 Concurrency model

- One `db.mu` mutex protects metadata: the current Version, memtable list,
  compaction state and snapshot list. It is never held during I/O.
- Reads take an atomic snapshot of {memtables, Version} and then run without
  locks.
- One flush goroutine and N compaction goroutines (default 1, configurable).
  They shut down through `Close()` with a `sync.WaitGroup` and a closed
  channel. Tests check that no goroutines leak.
- **Background errors are sticky:** if a flush or compaction fails with an
  I/O error, the DB becomes read-only, and every later write returns that
  error. There is no automatic retry, for fsyncgate reasons.

### 4.12 Public API sketch (for discussion)

```go
db, err := cairn.Open(dir, &cairn.Options{ /* zero value = sensible defaults */ })
defer db.Close()

err = db.Set(key, value, cairn.Sync)    // or cairn.NoSync
val, err := db.Get(key)                 // returns cairn.ErrNotFound if absent
err = db.Delete(key, cairn.Sync)

b := db.NewBatch(); b.Set(k1, v1); b.Delete(k2)
err = b.Commit(cairn.Sync)              // atomic: all ops or none

snap := db.NewSnapshot(); defer snap.Close()
it, err := db.NewIter(&cairn.IterOptions{LowerBound: lo, UpperBound: hi})
for it.First(); it.Valid(); it.Next() { ... }
err = it.Close()

m := db.Metrics()                       // per-level files/bytes, amplification, stalls, cache hits
```

Values returned by `Get` are copies the caller owns. Zero-copy reads need
lifetime rules that are easy to misuse; this can be revisited if profiles
show copying matters.

## 5. Durability contract (draft)

1. A write acknowledged with `Sync` survives process crashes and power
   loss, provided the storage device honors flushes.
2. A write acknowledged with `NoSync` survives a process crash but may be
   lost on power loss.
3. **Prefix property:** after any crash, the recovered state equals the state
   after some prefix of acknowledged writes, and that prefix includes every
   `Sync` write. Writes are never reordered, partially applied or
   resurrected.
4. Batches are atomic.
5. Corruption is always detected (checksums on every WAL fragment, block and
   manifest record) and reported as `ErrCorruption`. It is never returned as
   data.
6. A failed fsync or a failed background write puts the DB in a read-only
   error state. It is never retried.

## 6. Testing strategy (the centerpiece)

| Layer | What it does | What it catches |
|---|---|---|
| Unit tests | Table-driven tests per component | Logic errors |
| **Model-based tests** | Random operations (Set, Delete, Batch, Get, iterate with bounds, snapshot, flush, compact, reopen) run against Cairn and a trivially correct sorted-map model; every result must match. Seeded and reproducible. | Most semantic bugs: shadowing, tombstones, snapshots, iterator edge cases |
| **Metamorphic tests** | The same operation sequence under many configurations (tiny memtable, tiny blocks, no cache, aggressive compaction); results must be identical | Bugs in code paths that defaults rarely reach |
| **Crash tests** | Random workload on MemFS, crash at a random point, `CrashClone`, reopen, then check the durability contract (section 5) | Missing fsyncs, wrong ordering, recovery bugs |
| **Exhaustive crash points** (ALICE-style) | Record every FS operation of a small workload, then crash after each one in turn and recover | The flush/manifest ordering bugs that random testing misses |
| **Fault injection** | FaultFS injects EIO and bit flips; the DB must return an error or go read-only, and reopening must give a consistent state | Error-handling paths, fsyncgate behavior |
| **Fuzzing** | Native Go fuzz targets for every decoder (WAL, block, SST footer, manifest) plus fuzzed operation sequences | Panics and out-of-bounds reads on malformed input |
| **Real-process crash loop** | A stress binary writes with a verification log; a parent `kill -9`s it at random times and verifies after restart (a Linux CI job) | Bugs that only appear with the real OS |
| **Power-loss on a real FS** (stretch) | Run the crash loop on LazyFS in Docker and drop unsynced writes | Same as the MemFS crash tests, against a real kernel |
| Race detector and leak checks | Every test runs under `-race` in CI; goroutine leak checks on `Close` | Data races, leaked background goroutines |

Every random test prints its seed on failure so it can be replayed.
Background work can be driven step by step in tests (auto-compaction off,
manual `Flush` and `Compact`), which gives deterministic schedules without a
full simulation framework.

## 7. Benchmarks

- **Micro benchmarks** (`go test -bench`, `b.Loop`, `-benchmem`) for each
  component: skiplist insert and lookup, block encode and decode, Bloom
  probes, CRC throughput. Allocations per operation are tracked, and the
  goal is zero on hot paths.
- **Macro harness** (`cmd/cairn-bench`): the `db_bench` workloads (fillseq,
  fillrandom, overwrite, readrandom, readmissing, seekrandom, scan) plus YCSB
  A through F. It reports throughput, p50/p99/p99.9/max latency, **write,
  read and space amplification**, and stall time, as JSON and Markdown.
- **Head-to-head** against Pebble, goleveldb, Badger and bbolt, in a separate
  `bench/compare` module with its own `go.mod`, so the engine stays
  dependency-free.
- **Methodology** written down: dataset larger than the cache for read tests,
  warmup, at least 5 repetitions with variance shown (`benchstat`), and
  hardware, OS and sync mode recorded. The results page explains where Cairn
  loses and why.
- In CI, benchmarks only run once (`-benchtime=1x`) to prove they still
  work. GitHub's shared runners are too noisy to detect regressions.

## 8. Observability and tools

- `db.Metrics()`: an LSM shape table per level (files, bytes, score, bytes
  read and written), write amplification, cache hit rate, stall time, WAL
  and memtable sizes.
- `EventListener` callbacks: flush and compaction begin and end, WAL
  rotation, background errors, write stalls. An `slog.Logger` option.
  pprof labels on background goroutines.
- A **`cairn` CLI** (zero dependencies, standard `flag` package):
  `cairn wal dump`, `cairn sst dump|check`, `cairn manifest dump`,
  `cairn check` (verify every checksum in a DB), `cairn stats`. These tools
  are also the main debugging aid while building the engine.

## 9. Non-goals for v1

Transactions (beyond atomic batches and snapshots), replication or
distribution, column families, Windows, direct I/O, encryption at rest, and
TTL. Each is a legitimate extension, but none is required to show storage
engine depth.

## 10. Milestones

Each milestone ends with its tests green and an ADR for any decision made.

| # | Milestone | Ends with |
|---|---|---|
| M0 | Plumbing | Repo, CI, lint, docs skeleton *(done)* |
| M1 | VFS (OS, MemFS with crash simulation, FaultFS) + WAL + memtable + recovery | A durable in-memory store, crash-tested from day one |
| M2 | SSTable writer and reader + flush + MANIFEST and versions | Data survives memtable rotation; `cairn sst dump` |
| M3 | Iterators (merging, bidirectional, bounds) + snapshots + model-based tests | Full read API proven against the model |
| M4 | Leveled compaction + background scheduling + stalls + sticky errors | A real LSM; metamorphic and exhaustive crash tests |
| M5 | Block and table cache + Bloom filters + metrics and events | Read performance; amplification metrics |
| M6 | Benchmark harness + comparison module + results page | Published, reproducible numbers |
| M7 | CLI tools, fuzzing expansion, real-process crash loop, docs polish | **v0.1.0** release |
| Stretch | Key-value separation (WiscKey-style blob files), Ribbon filters, S3-FIFO, range deletes, LazyFS CI job, a Redis-protocol (RESP) server demo | |

## 11. Open decisions (to settle together)

1. **Compression.** (a) None in v1: no dependencies, with the block trailer's
   compression byte reserving room for later. (b) Snappy or zstd via
   `klauspost/compress`, the engine's one dependency, with roughly 2 to 4
   times less disk use on typical data. (c) Write a Snappy codec ourselves:
   educational, but it pulls focus. *Recommendation: (a) now, revisit at M5.*
2. **Memtable.** Arena single-writer skiplist from the start (section 4.4), or
   a mutex plus pointer skiplist first and the arena later as a measured
   optimization (a good "I profiled it" story, but more total work).
   *Recommendation: arena from the start; it is self-contained and easy to
   test.*
3. **Compaction.** Leveled only (recommended), or leveled plus tiered behind an
   option (more to explain and test, and it allows a compaction comparison
   chart).
4. **Key-value separation** as a stretch goal or a core goal. Pebble shipped it
   in 2025 (CockroachDB reports about 50% less write amplification for about
   20% more space). It is impressive but adds blob-file garbage collection.
   *Recommendation: stretch, after v0.1.0.*
5. **License.** Apache-2.0 (patent grant; used by Pebble, etcd and Badger) or
   MIT. *Recommendation: Apache-2.0.*
6. **Go version floor.** `go 1.26` (currently set, covers both supported
   releases) or `go 1.27`.
7. **Server demo.** A small RESP server so `redis-cli` and `redis-benchmark`
   work against Cairn. Fun and demo-friendly, but outside the engine.

## 12. References

- P. O'Neil et al., "The Log-Structured Merge-Tree (LSM-Tree)", Acta Informatica, 1996.
- LevelDB implementation notes: `doc/impl.md`, `doc/log_format.md`, `doc/table_format.md` in google/leveldb.
- RocksDB wiki: leveled compaction, write stalls, WAL recovery modes, BlobDB.
- Pebble source (cockroachdb/pebble) and the Cockroach Labs blog: "Metamorphic testing the database", "Value separation in Pebble".
- L. Lu et al., "WiscKey: Separating Keys from Values in SSD-conscious Storage", FAST 2016.
- N. Dayan et al., "Monkey: Optimal Navigable Key-Value Store", SIGMOD 2017; "Dostoevsky", SIGMOD 2018.
- M. Athanassoulis et al., "Designing Access Methods: The RUM Conjecture", EDBT 2016.
- T. S. Pillai et al., "All File Systems Are Not Created Equal" (ALICE), OSDI 2014.
- A. Rebello et al., "Can Applications Recover from fsync Failures?", USENIX ATC 2020.
- M. Ramos et al., "When Amnesia Strikes: Understanding and Reproducing Data Loss Bugs with Fault Injection" (LazyFS), VLDB 2024.
- A. Crotty et al., "Are You Sure You Want to Use MMAP in Your DBMS?", CIDR 2022.
- J. Yang et al., "FIFO Queues are All You Need for Cache Eviction" (S3-FIFO), SOSP 2023.
- P. Dillinger, S. Walzer, "Ribbon filter: practically smaller than Bloom and Xor", 2021.
- A. Petrov, *Database Internals*, ch. 7; M. Kleppmann, *Designing Data-Intensive Applications*, ch. 3.
