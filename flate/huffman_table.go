package flate

import "github.com/vahid-sohrabloo/fastcompress/internal/deflate"

var (
	// ErrBadHuffmanTable is returned by HuffmanTable.UnmarshalBinary for
	// data that MarshalBinary did not write.
	ErrBadHuffmanTable = deflate.ErrBadHuffmanTable

	// ErrNoTrainingData is returned by TrainHuffmanTable when no sample is
	// at least 512 bytes long and compressible.
	ErrNoTrainingData = deflate.ErrNoTrainingData
)

// A HuffmanTable holds ready-made Huffman codes for one kind of data, for
// Compressor.SetHuffmanTable (and the same method of the Writers and of
// packages gzip and zlib). They copy it, so one table can be given to any
// number of them.
//
// It is an aid for the compressor only: the output contains the codes, and
// any DEFLATE decoder reads it without the table.
//
// The zero value is an empty table, the same as nil for SetHuffmanTable.
type HuffmanTable deflate.HuffmanTable

// TrainHuffmanTable makes a table for data like samples: typical inputs,
// whole, a few dozen of them or more. Every sample counts the same, however
// long it is; of one above 32 KiB only the first 32 KiB are used, and ones
// below 512 bytes or that hardly compress are skipped. If none is left it
// returns ErrNoTrainingData.
//
// The table only holds symbol statistics, not parts of the samples, but it
// and every output made with it do reveal, roughly, how often each byte
// value occurs in them.
func TrainHuffmanTable(samples [][]byte) (*HuffmanTable, error) {
	t, err := deflate.TrainHuffmanTable(samples)
	if err != nil {
		return nil, err
	}
	return (*HuffmanTable)(t), nil
}

// MarshalBinary encodes the table (170 bytes), to be kept in a file or
// embedded in a program. It returns ErrBadHuffmanTable for an empty table.
func (t *HuffmanTable) MarshalBinary() ([]byte, error) {
	b := (*deflate.HuffmanTable)(t).Append(nil)
	if _, err := deflate.ParseHuffmanTable(b); err != nil {
		return nil, err
	}
	return b, nil
}

// UnmarshalBinary sets t to the table encoded in data by MarshalBinary.
// Compressors that were given t before are not affected. On error
// (ErrBadHuffmanTable) t is unchanged.
func (t *HuffmanTable) UnmarshalBinary(data []byte) error {
	n, err := deflate.ParseHuffmanTable(data)
	if err != nil {
		return err
	}
	*t = HuffmanTable(*n)
	return nil
}

// SetHuffmanTable makes level 1 use the ready-made Huffman codes of t
// instead of building codes for every block, which on inputs of a few KiB
// is about as much work as the rest. nil turns it off (the default).
//
// It applies to inputs of 512 bytes to 64 KiB, compressed without history
// (Compress, AppendCompress, or a Writer without a dictionary that gets at most
// 64 KiB, in all or before the first Flush) and with the skip mode SkipOff or SkipFast; these are
// searched as with SetSmallInputTuning(true), whether that is on or not.
// Other levels and inputs are unaffected.
//
// The gain is larger the shorter the input. With a table trained on the same
// kind of data JSON of 1-8 KiB was compressed 1.7-2.5x as fast as with
// SetSmallInputTuning alone, for 4-7.5% more output, and JSON of 8-64 KiB 1.4x
// as fast, for 2.5-3% more; HTML, source code, SVG and machine code of up to
// 32 KiB 1.1-1.25x as fast, for 2.5-5% more. Single inputs can come out much
// larger (up to 43% in those tests). A block that the table suits clearly
// worse than its training data gets codes of its own, as without a table:
// data of another kind is safe to compress, but gains less, or takes up to
// 20% longer if no block suits the table.
//
// The output depends on the input and t only (with a dst of CompressBound
// bytes; into a smaller one the table's output may not fit where another one
// does). It differs from libdeflate's.
//
// The call allocates about 120 KiB. It replaces SetAdaptiveHuffman(true).
func (c *Compressor) SetHuffmanTable(t *HuffmanTable) {
	c.c.SetHuffmanTable((*deflate.HuffmanTable)(t))
}

// SetAdaptiveHuffman turns on or off (the default) a Huffman table as of
// SetHuffmanTable that the Compressor makes by itself from its recent inputs
// and keeps up to date. It needs no samples, and suits a Compressor that gets
// many inputs of one kind.
//
// It applies to the same inputs as SetHuffmanTable. In the same tests it was
// 1.5-2.1x as fast as SetSmallInputTuning alone on JSON of 1-8 KiB, for 5-8%
// more output, and 1.1-1.4x on the rest, for 2-6% more. If the inputs are too
// different from each other for a common table it mostly turns itself off.
//
// The output then depends on the earlier inputs too: the same input can give
// different bytes on every call (all of which decode to it). It also reveals,
// roughly, how often each byte value occurs in those earlier inputs; do not
// share such a Compressor between users who must not learn that about each
// other.
//
// The call forgets what was learnt and, with on, allocates about 120 KiB. It
// replaces SetHuffmanTable.
func (c *Compressor) SetAdaptiveHuffman(on bool) { c.c.SetAdaptiveHuffman(on) }
