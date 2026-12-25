# cairn

A small key-value storage engine in Go, built from scratch to learn how
LSM-tree databases work. Standard library only.

## How it works

- **Write:** append to a write-ahead log (WAL) → fsync → update the
  in-memory table (memtable).
- **Flush:** at 4 MB, the memtable is written to disk as a sorted,
  immutable file (SSTable).
- **Read:** memtable first, then SSTables from newest to oldest. A Bloom
  filter skips tables that can't hold the key.
- **Compact:** merges all SSTables into one, dropping old values and
  deleted keys.

The byte layouts and crash cases are in [architecture.md](docs/architecture.md).

## Try it

```
git clone https://github.com/sasmith-14/cairn
cd cairn
go build -o cairn ./cmd/cairn

./cairn put cat meow
./cairn get cat
./cairn scan a z
./cairn del cat
./cairn stats
./cairn bench
```

## Benchmarks

From `./cairn bench` on my Mac, with 100-byte values:

| What | Result |
|---|---|
| Puts, fsync on (default) | 288 per second |
| Puts, fsync off | 540,291 per second |
| Table lookups skipped by Bloom filters (missing keys) | 99.19% |
| Disk space after compaction | 24.5 MB → 7.5 MB (69% smaller) |

- With fsync on, every put waits for the disk, about 3.5 ms each. That is
  the price of not losing it.
- The compaction test writes the same 50,000 keys 4 times, so most of the
  data is old copies. Data with fewer overwrites shrinks less.

## Crash test

`TestCrashRecovery` starts a separate process that writes keys, kills it
with `kill -9` at a random moment, reopens the database and checks every
key whose `Put` had returned. It does this 20 times on the same database,
about 4,000 keys in total, and none may be missing.

`kill -9` proves recovery from a process crash. It does not simulate a
power cut, because the operating system keeps running.

```
go test ./...
```

## Limits

- SSTables are loaded fully into RAM, so data must fit in memory.
- Compaction runs only when you call it, and it blocks reads and writes.
- Only one process may open a database folder at a time, and nothing
  enforces this.
- The folder itself is not fsynced after a rename, so a power cut right
  after a flush could lose the new file's name on some filesystems.
