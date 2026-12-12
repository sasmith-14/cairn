## 1. Public api
Operations: 
a)open - open the db
b)get - get a key
c)put - insert a new key or replace exisiting one 
d)delete - delete a key
e)close - close the db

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
The memtable is ram, so it can't hold everything and an unbounded wal makes restart replay slow. At 4 MiB, the memtable is written to disk as a sorted, immutable file (SSTable) and a fresh WAL starts after the SSTable fsynced. Therefore memtable uses bounded ram and the wal only replays at about 4MiB

## 6. SSTable byte layout

## 7. Read path
Search order: memtable, then SSTables newest to oldest because a newer value overwrites the older one
Stop at the first entry found for the key
A value means return it, a tombstone means return ErrNotFound right away because searching more would give deleted values

## 8. Bloom filter
What it is: a bit array per SSTable, kept in RAM
It could tell us two things: "Definitely not" → skip the file, "maybe" → read it
It never gives a false "not here", but sometimes a false "maybe", because keys can share bits
Lookups for missing keys usually skip the disk, only a false 'maybe' costs a wasted read.
