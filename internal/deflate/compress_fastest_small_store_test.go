package deflate

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"math/rand/v2"
	"testing"
)

// skewedBytes returns random bytes of which a share of extra/256 is one of 64
// values, the others any.
func skewedBytes(seed uint64, n, extra int) []byte {
	r := rand.New(rand.NewPCG(seed, 5))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
		if r.IntN(256) < extra {
			b[i] &= 63
		}
	}
	return b
}

// Random data is stored without building codes, and everything that codes
// alone or a few matches make smaller is not.
func TestFastestSmallStore(t *testing.T) {
	c := fsCompressor(t)
	for _, n := range []int{fsSample, 1500, 5000, 65535, 65536, 65537, fsSegmentLength, 400000} {
		for seed := range uint64(20) {
			in := randData(seed, n)
			if !fsIncompressible(in, 0) {
				t.Errorf("%d random bytes, seed %d: not detected", n, seed)
			}
			got := compressAt(t, c, in)
			if err := checkDecode(t, got, in); err != nil {
				t.Fatal(err)
			}
			if over := len(got) - n; over > 5*(3*(n/fsSegmentLength)+3) {
				t.Errorf("%d random bytes: %d more in the output", n, over)
			}
		}
		for name, in := range map[string][]byte{
			"hex":    []byte(hex.EncodeToString(randData(1, n)))[:n],
			"base64": []byte(base64.StdEncoding.EncodeToString(randData(2, n)))[:n],
			"skewed": skewedBytes(3, n, 128),
		} {
			if fsIncompressible(in, 0) {
				t.Errorf("%s, %d bytes: taken for incompressible", name, n)
			}
			if got := compressAt(t, c, in); n >= 5000 && len(got) > n*99/100 {
				t.Errorf("%s, %d bytes: output of %d", name, n, len(got))
			}
		}
	}
	if in := randData(1, 10000); fsIncompressible(in, len(in)/fsStoreMatchedDiv+1) {
		t.Error("stored in spite of matches")
	}
	if fsIncompressible(randData(1, fsSample-1), 0) {
		t.Error("sampled a block shorter than the sample")
	}
}

// A random block is stored without codes (finishBlock counts an end of block),
// and blocks with codes or matches worth having are not.
func TestFastestSmallStorePath(t *testing.T) {
	c := fsCompressor(t)
	table, err := TrainHuffmanTable([][]byte{jsonLike(1, 20000)})
	if err != nil {
		t.Fatal(err)
	}
	withTable := fsCompressor(t)
	withTable.SetHuffmanTable(table)
	for _, c := range []*Compressor{c, withTable} {
		if compressAt(t, c, randData(1, 10000)); c.freqs.litlen[deflateEndOfBlock] != 0 {
			t.Error("codes built for random data")
		}
	}

	// Matches over 4% of a block with the histogram of random data.
	in := bytes.Repeat(randPerm(1), 10)
	in = append(in, randData(2, 60000-len(in))...)
	if !fsIncompressible(in, 0) {
		t.Error("the bytes do not look random")
	}
	if got := len(compressAt(t, c, in)); got > len(in)-2000 {
		t.Errorf("%d bytes with 2300 in matches: output of %d", len(in), got)
	}

	// Records of 32 random bytes and some base64, at any sampling distance.
	for text := 8; text <= 224; text += 8 {
		for _, n := range []int{4096, 65536, fsSegmentLength} {
			in := randData(3, n)
			for i := range in {
				if i%(32+text) >= 32 {
					in[i] = base64Alphabet[in[i]&63]
				}
			}
			best := len(compressAt(t, NewHuffmanOnlyCompressor(), in))
			if got := len(compressAt(t, c, in)); got > best+best/30 {
				t.Errorf("records of 32+%d, %d bytes: %d bytes, %d with codes", text, n, got, best)
			}
		}
	}

	// Records whose random fields any half of the pieces can all hit.
	for _, tc := range []struct{ n, record, random int }{
		{65536, 16384, 11 << 10},
		{fsSample, 64, 32},
		{4096, 512, 256},
	} {
		in := randData(4, tc.n)
		for i := range in {
			if i%tc.record >= tc.random {
				in[i] = "0123456789abcdef"[in[i]&15]
			}
		}
		best := len(compressAt(t, NewHuffmanOnlyCompressor(), in))
		if got := len(compressAt(t, c, in)); got > best+best/30 {
			t.Errorf("%d bytes of records of %d random bytes and %d hex: %d bytes, %d with codes",
				tc.n, tc.random, tc.record-tc.random, got, best)
		}
	}

	// 160 values: 8% smaller with codes, so hardly ever stored.
	stored := 0
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 9))
		in := make([]byte, 60000)
		for i := range in {
			in[i] = byte(r.IntN(160))
		}
		if fsIncompressible(in, 0) {
			stored++
		}
	}
	if stored > 3 {
		t.Errorf("%d of 300 blocks of 160 values stored", stored)
	}
}

const base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// randPerm returns the 256 byte values in a random order.
func randPerm(seed uint64) []byte {
	b := make([]byte, 256)
	for i, v := range rand.New(rand.NewPCG(seed, 3)).Perm(256) {
		b[i] = byte(v)
	}
	return b
}

// What storing costs on skewed bytes, against the codes: about the 4.7% of
// fsSampleMaxPairs at most (blocks with untypical samples can lose more).
func TestFastestSmallStoreLoss(t *testing.T) {
	c := fsCompressor(t)
	for extra := 0; extra <= 128; extra += 4 {
		in := skewedBytes(uint64(extra), 60000, extra)
		got := len(compressAt(t, c, in))
		// The same block with codes of its own.
		if best := len(compressAt(t, NewHuffmanOnlyCompressor(), in)); got > best+best/20 {
			t.Errorf("extra %d: %d bytes, %d with codes", extra, got, best)
		}
	}
}

// Stored blocks next to others, into buffers of every size near the needed.
func TestFastestSmallStoreSpace(t *testing.T) {
	c := fsCompressor(t)
	for _, in := range [][]byte{
		randData(1, 2000),
		append(jsonLike(1, fsSegmentLength), randData(2, fsSegmentLength)...),
		append(randData(3, fsSegmentLength), jsonLike(4, 20000)...),
	} {
		want := compressAt(t, c, in)
		if err := checkDecode(t, want, in); err != nil {
			t.Fatal(err)
		}
		if got := c.AppendCompress(nil, in); !bytes.Equal(got, want) {
			t.Fatal("AppendCompress differs")
		}
		for d := -20; d <= 20; d++ {
			n := len(want) + d
			dst := bytes.Repeat([]byte{0xA5}, n+16)
			k := c.Compress(dst[:n:n], in)
			if d >= 0 && !bytes.Equal(dst[:k], want) || d < 0 && k != 0 {
				t.Fatalf("dst of %d bytes for %d: %d", n, len(want), k)
			}
			if !bytes.Equal(dst[n:], bytes.Repeat([]byte{0xA5}, 16)) {
				t.Fatal("written past the end")
			}
		}
	}
}
