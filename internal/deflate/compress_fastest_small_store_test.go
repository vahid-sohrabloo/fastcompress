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

// What storing costs on bytes of every skew, against the codes: the 1.7% of
// fsSampleMaxSum, and some for samples that are not typical.
func TestFastestSmallStoreLoss(t *testing.T) {
	c := fsCompressor(t)
	for extra := 0; extra <= 128; extra += 4 {
		in := skewedBytes(uint64(extra), 60000, extra)
		got := len(compressAt(t, c, in))
		// The same block with codes of its own.
		if best := len(compressAt(t, NewHuffmanOnlyCompressor(), in)); got > best+best/40 {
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
