# cairn

**An embeddable, crash-safe key-value storage engine in pure Go, built on an LSM tree.**

Same family as LevelDB, RocksDB, Pebble and Badger. Cairn won't out-tune Pebble, so it competes on a different axis:

> Every durability and correctness claim is written down precisely and backed by a test that tries to break it.

> [!NOTE]
> **Status: early development.** Repository plumbing (M0) is done and the core types (M1) are in progress. There is no usable public API yet. The API below is the target, not current behavior. See the [roadmap](#roadmap).

## Target API

```go
db, err := cairn.Open("/path/to/db", nil)
if err != nil { ... }
defer db.Close()

err = db.Set([]byte("hello"), []byte("world"), cairn.Sync)
value, err := db.Get([]byte("hello"))
```

Keys and values are byte slices ordered bytewise. Planned: point reads and writes, atomic batches, snapshots, and bounded bidirectional iterators.

## Design

```mermaid
flowchart LR
    W[Set / Delete / Batch] --> C[Commit pipeline<br/>seqnums + group commit]
    C --> WAL[(WAL)]
    C --> M[Memtable<br/>arena skiplist]
    M -- full --> I[Immutable memtables]
    I -- flush --> L0[L0 SSTables]
    L0 -- leveled compaction --> LN[L1 … L6]
    R[Get / Iterator / Snapshot] --> M & I & L0 & LN
    MF[(MANIFEST + CURRENT)] -. live file set .-> L0 & LN
```

- **WAL with group commit:** one fsync covers many concurrent writers.
- **SSTables:** prefix-compressed blocks, Bloom filters, and a CRC-32C on every block.
- **Leveled compaction** in the background, with write stalls as backpressure when L0 grows.
- **All file I/O goes through a VFS interface,** so tests can swap in an in-memory FS that simulates crashes or a FaultFS that injects EIO and bit flips.
- **No dependencies** in the engine module. Benchmarks against other engines live in a separate module.

The full reasoning, with references (ALICE, fsyncgate, the RUM conjecture, LazyFS), is in the [design proposal](docs/design/proposal.md).

## Durability contract (draft)

1. A write acknowledged with `Sync` survives a process crash and power loss, provided the device honors flushes.
2. A write acknowledged with `NoSync` survives a process crash, but may be lost on power loss.
3. **Prefix property:** after any crash, the state equals some prefix of acknowledged writes that includes every `Sync` write. Writes are never reordered, partially applied or resurrected.
4. Batches are atomic.
5. Corruption is always detected and reported as `ErrCorruption`, never returned as data.
6. A failed fsync or background write puts the DB in a read-only error state. It is never retried.

## How it will be tested

| Layer | What it catches |
|---|---|
| Model-based tests against a sorted-map oracle | Shadowing, tombstone, snapshot and iterator bugs |
| Metamorphic tests across configurations | Bugs in code paths the defaults rarely reach |
| Random and exhaustive (ALICE-style) crash points on MemFS | Missing fsyncs, wrong flush/manifest ordering |
| Fault injection (EIO, bit flips) | Error handling and fsyncgate-style behavior |
| Go fuzzing of every decoder | Panics on malformed WAL, block, footer and manifest input |
| Real-process `kill -9` loop and LazyFS power loss | Bugs that only appear with a real kernel |
| Mutation runs that plant durability bugs | Tests that pass without actually checking anything |

## Roadmap

- [x] **M0** Repository, pinned tools, lint, Makefile, ADRs
- [ ] **M1** Core types *(internal keys, sequence numbers and file naming done)*, VFS with crash simulation, WAL, memtable, recovery
- [ ] **M2** SSTable writer and reader, flush, MANIFEST and versions
- [ ] **M3** Merging iterators, snapshots, model-based tests
- [ ] **M4** Leveled compaction, background scheduling, stalls, sticky errors
- [ ] **M5** Block and table cache, Bloom filters, metrics and events
- [ ] **M6** Benchmark harness and head-to-head results (Pebble, goleveldb, Badger, bbolt)
- [ ] **M7** `cairn` CLI tools, fuzzing expansion, crash loop: **v0.1.0**

Linux and macOS only, since Windows can't fsync a directory.

## Development

Requires Go 1.26+.

```sh
make test     # tests in random order, no cache
make race     # race detector
make check    # every CI gate: tidy, lint, race, vuln
make help     # all targets
```

Design decisions are recorded in [`docs/adr/`](docs/adr/).

## License

[Apache-2.0](LICENSE)
