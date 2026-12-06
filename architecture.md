## 1.public api
Operations: 
a)open - open the db
b)get - get a key
c)put - insert a new key or replace exisiting one 
d)delete - delete a key
e)close - close the db

Keys and values are []byte because bytes are fundamental and can store anything
Put is an upsert because a separate Update would have to check if the key exists before every write, which means searching memory and several files on disk. LSM engines stay fast by skipping this.
Get returns an error instead of a bool because a bool can't tell apart "if a key is missing" from "if something is broken".
