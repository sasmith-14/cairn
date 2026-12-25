## 1. Public api
Operations: 
a)open - open the db
b)get - get a key
c)put - insert a new key or replace exisiting one 
d)delete - delete a key
e)close - close the db
f)scan - get all keys from start up to (not including) end, in sorted order
g)compact - merge all SSTables into one
h)stats - show memtable keys, SSTables, disk size and bloom counts
i)setsync - turn the fsync after every write on or off

Keys and values are []byte because bytes are fundamental and can store anything
Put is an upsert because a separate Update would have to check if the key exists before every write, which means searching memory and several files on disk. LSM engines stay fast by skipping this.
Get returns an error instead of a bool because a bool can't tell apart "if a key is missing" from "if something is broken".

## 2. WAL byte layout
The record order:
1)checksum = 4 bytes (CRC32)
2)type = 1 byte (put = 0 and delete = 1)
3)key length = 4 bytes
4)value length = 4 bytes
5)key = keyLen bytes
6)value = valLen bytes

Header (checksum + type + keyLen + valLen) = 13 bytes

What does the checksum cover?
It should cover everything after the checksum: type, keyLen, valLen, key, and value.

Delete uses type = 1 and valLen = 0

What replay does when it finds a torn record:
it just stops the replay

If fewer than 13 bytes remain, or the key/value bytes are cut short, the record is torn, so stop replay

## 3. Write path
If power dies right after append but before the memtable update then the write is not lost cuz its already in the wal and the wal is just replayed to recover the write (records) because append fsyncs before returning

## 4. Crash replay
We only apply a record after its CRC passes to avoid any torn records (garbage trails)

If we don't truncate the file to offset then the new record is appened after the garbage bytes and when the wal is replayed the crc doesnt match and it stops at the garbage trail and the new write is silently lost

## 5. Why SSTables
The memtable is ram, so it can't hold everything and an unbounded wal makes restart replay slow. At 4 MiB, the memtable is written to disk as a sorted, immutable file (SSTable) and a fresh WAL starts after the SSTable fsynced. Flush happens right after a put makes the memtable full. Therefore the memtable uses bounded RAM, and the WAL only ever replays at most 4 MiB

## 6. SSTable byte layout

    | data records | sparse index | bloom bits | footer (12B) |

### 6.1 What it is
An SSTable is a file created when the MemTable flushes to disk. It is sorted by key, so lookups can binary search the index and range scans can read sequentially. It is immutable: once written, it is never modified in place

### 6.2 Record layout
Each record is: kind (1B) | keyLen (4B) | valLen (4B) | key | value. kind is 0 for a put and 1 for a tombstone. Both lengths come first so the reader can read one fixed 9-byte header and know the full record size. We store tombstones on disk because otherwise a read would fall through to an older SSTable and return the deleted key's old value.
Example: cat → meow = 1B (0) + 4B (3) + 4B (4) + 3B "cat" + 4B "meow" = 16 bytes

### 6.3 Sparse index
Every 16th key (and always the first key) is stored with its byte offset in the file, as keyLen (4B) | key | offset (4B). It is sparse instead of dense because storing every key takes too much RAM, while sampling keeps the index small in memory. To Get a key, we find the last index key that is less than or equal to the target key, jump to its offset, and scan forward until we find the key, pass a larger key, or reach the end of the data block. The scan reads at most 16 records, because the next index key starts the next group

### 6.4 Bloom block
The bloom block holds the Bloom filter's bits and sits right after the index. On Get it is checked first because it is small and lives in memory, so a NO costs 0 disk reads. Only a "maybe" goes on to the index and data

### 6.5 Footer
The footer tells the reader where everything starts. It is at the end because the offsets are only known after the data, index and bloom block are written. It is a fixed 12 bytes: index offset (4B), bloom offset (4B), and magic number (4B). The reader finds it at offset fileSize − 12. The reader rejects a file under 12 bytes or with a wrong magic, and checks indexOffset ≤ bloomOffset ≤ footer. A corrupt file gives an error instead of a panic.
Example: a 500-byte file → footer at 488 → index at 300, bloom at 420

## 7. Read path
Search order: memtable, then SSTables newest to oldest because a newer value overwrites the older one
Stop at the first entry found for the key
A value means return it, a tombstone means return ErrNotFound right away because searching more would give deleted values
If a file has no record of the key, keep going to the older file. Only a found record (a value or a tombstone) stops the search

## 8. Bloom filter
What it is: a bit array per SSTable, kept in RAM
It could tell us two things: "Definitely not" → skip the file, "maybe" → read it
It never gives a false "not here", but sometimes a false "maybe", because keys can share bits
Lookups for missing keys usually skip the whole table; only a false "maybe" costs a wasted search (Tables are loaded in RAM here, so this saves CPU work, not disk reads)
10 bits per key and k = 7 hashes give about 1% false "maybe" (my test measured 10/1000).
Tombstones go into the bloom too. Otherwise the bloom says NO, the tombstone is skipped, and the older file's deleted value comes back.

## 9. Flush and files on disk
Steps: write NNNNNN.sst.tmp → fsync → close → rename to NNNNNN.sst → open it → fresh memtable → close, delete and reopen the WAL.
The SSTable must be durable before the WAL is deleted, so the data is always in at least one safe place. A crash in between only leaves a harmless duplicate.
Files are named %06d.sst (000001, 000002…), so name order = age order.
On Open: replay the WAL, then load every *.sst oldest → newest and set nextID = biggest number + 1, so a flush never reuses (and overwrites) a name.
Leftover .tmp files from a crash don't match *.sst and are ignored.

## 10. Compaction
Why:
Each flush adds a new SSTable, so overwritten values and tombstones pile up—wasting disk space and slowing down Get. Compaction merges the pile back into one clean file.
Rule:
Newest version wins and older ones are discarded. If a key's newest entry is a tombstone, it is dropped completely—safe because every SSTable is merged together, leaving no older file behind to resurrect it.
Steps:
Read all SSTables, merge keys (newest wins), write to a .tmp file, fsync, rename it to the final SSTable name, swap the in-memory list, and delete the old files.
Crash safety:
If power dies before the rename, the original SSTables are untouched and the partial .tmp file is ignored on restart. If power dies after the rename but before cleanup, the new file is intact, but the old files linger and could resurrect dropped tombstones. To prevent this, the compacted file is named NNNNNN.c.sst with the next ID, so it is always the newest. On Open, if a .c.sst exists, every .sst with a smaller ID is deleted before loading, which is safe because compaction already merged all of them.

## 11. Scan & Concurrency

### Scan(start, end)
- Returns every live key in [start, end): start is included, end is not.
- Collects entries from SSTables oldest-first, then the memtable last.
- mergeEntries keeps the LAST value it sees per key, so newest wins.
- Tombstoned keys are dropped by the merge, so deleted keys never appear.
- Result is sorted by key.

### Locking (sync.RWMutex)
- RLock: Get, Scan. Many readers can run at once.
- Lock: Put, Delete, Compact, Close. A writer runs alone.
- Close takes Lock so it waits for in-flight operations to finish.
- RWMutex is not reentrant, so internal helpers (flush, etc.) never lock.
  Only the public methods lock.

## 12. Durability (tested with kill -9)

Promise: if Put returned, the key survives a process crash.

Test (crash_test.go):
- Parent re-runs the test binary as a child (TestCrashChild).
- Child Puts k000000, k000001, ... and prints "ok N" only after Put returns.
- Parent kill -9s it at a random point (no Close, no defer).
- Parent reopens the DB and checks every key 0..N.
- 20 rounds in the same dir, with ~14 KB values; the child compacts
  every 150 keys, so flushes and compactions run between the kills.

Why it holds:
- WAL is fsynced before Put returns.
- Torn WAL tail fails its CRC -> replay stops there (never acked).
- SSTs are written to .tmp + fsync + rename -> never half a table.
- Crash after compaction rename -> Open deletes smaller-id SSTs.

Result: 20/20 rounds, no promised key lost (about 4,000 keys per run;
the count varies because the kill point is random).

Not tested: a real power cut. kill -9 stops only the process, so the OS
still writes out what it was given.
