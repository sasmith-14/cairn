package base

// InternalIterator iterates over internal keys in Compare order. Memtables,
// SSTable blocks, whole SSTables, levels and the merging iterator all
// implement it, so they compose freely.
//
// The positioning methods leave the iterator either on an entry (Valid
// reports true) or exhausted. Key and Value may only be called when Valid is
// true, and the slices they return are only valid until the next positioning
// call; callers that keep them must copy.
type InternalIterator interface {
	// SeekGE moves to the first entry whose key is >= key.
	SeekGE(key InternalKey)
	// SeekLT moves to the last entry whose key is < key.
	SeekLT(key InternalKey)
	// First moves to the first entry.
	First()
	// Last moves to the last entry.
	Last()
	// Next moves to the following entry. The iterator must be Valid.
	Next()
	// Prev moves to the preceding entry. The iterator must be Valid.
	Prev()

	Valid() bool
	Key() InternalKey
	Value() []byte

	// Error returns any error the iterator hit. An iterator that hit an error
	// is not Valid.
	Error() error
	// Close releases resources and returns the iterator's error, if any.
	Close() error
}
