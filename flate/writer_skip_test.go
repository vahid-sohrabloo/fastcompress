package flate_test

// This file is shared: flate/writer_skip_test.go, gzip/writer_skip_test.go
// and zlib/writer_skip_test.go are identical apart from the package clause
// and the import path of the package under test (pkg).
// TestWriterSkipSharedFileInSync checks the copies.

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/flate"
	pkg "github.com/vahid-sohrabloo/fastcompress/flate"
)

// skipSetter is the incompressible-data shortcut's methods, which the
// Writers and Compressors of flate, gzip and zlib all have.
type skipSetter interface {
	SetSkipIncompressible(on bool)
	SkipIncompressible() bool
}

// skipStreamData returns compressible stream data around random runs: one
// over several chunks, one inside a chunk, and the same text again after
// it (matches reaching across the random run).
func skipStreamData() []byte {
	r := rand.New(rand.NewPCG(7, 8))
	rnd := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		return b
	}
	text := streamData(11, 400<<10)
	var b []byte
	b = append(b, text[:300<<10]...)
	b = append(b, rnd(writerChunk+(700<<10))...)
	b = append(b, text[300<<10:]...)
	b = append(b, rnd(100<<10)...)
	b = append(b, text[:20<<10]...)
	b = append(b, rnd(20<<10)...)
	b = append(b, text[:200<<10]...)
	return b
}

// skipWriter returns a Writer at level with the shortcut on.
func skipWriter(t testing.TB, b *bytes.Buffer, level int) streamWriter {
	t.Helper()
	z := mustWriter(t, b, level)
	s := z.(skipSetter)
	if s.SkipIncompressible() {
		t.Fatalf("level %d: the shortcut is on in a new Writer", level)
	}
	s.SetSkipIncompressible(true)
	if !s.SkipIncompressible() {
		t.Fatalf("level %d: SetSkipIncompressible(true) did not turn it on", level)
	}
	return z
}

// The Writer with the shortcut on: whole, small odd-sized and random
// writes, Flush at random points and in the middle of a random run, Reset
// (which keeps the shortcut); every stream decodes, the size is
// essentially the shortcut-off size, and without Flush the stream does not
// depend on the write sizes.
func TestWriterSkipIncompressible(t *testing.T) {
	data := skipStreamData()
	levels := []int{pkg.HuffmanOnly, 0, 1, 2, 5, 6, 8, 10, 12}
	if testing.Short() {
		levels = []int{1, 6, 10}
	}
	for _, level := range levels {
		var off bytes.Buffer
		writeAll(t, mustWriter(t, &off, level), rand.New(rand.NewPCG(1, 1)), data, len(data), 0)

		var whole bytes.Buffer
		z := skipWriter(t, &whole, level)
		writeAll(t, z, rand.New(rand.NewPCG(2, 2)), data, len(data), 0)
		checkStream(t, whole.Bytes(), data, false)
		if lim := off.Len() + off.Len()/1000 + 64; whole.Len() > lim {
			t.Fatalf("level %d: %d bytes with the shortcut, %d without", level, whole.Len(), off.Len())
		}
		if (level == pkg.HuffmanOnly || level == 0) != bytes.Equal(whole.Bytes(), off.Bytes()) {
			t.Fatalf("level %d: output with the shortcut equal to without: %v", level,
				bytes.Equal(whole.Bytes(), off.Bytes()))
		}

		// Reset keeps the shortcut; small odd-sized writes give the same
		// stream.
		var small bytes.Buffer
		z.Reset(&small)
		if !z.(skipSetter).SkipIncompressible() {
			t.Fatalf("level %d: Reset turned the shortcut off", level)
		}
		for p := 0; p < len(data); {
			k := min(len(data)-p, 1+p%7)
			if n, err := z.Write(data[p : p+k]); n != k || err != nil {
				t.Fatalf("level %d: Write = %d, %v", level, n, err)
			}
			p += k
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(small.Bytes(), whole.Bytes()) {
			t.Fatalf("level %d: 1..7-byte writes give %d bytes, one write %d", level, small.Len(), whole.Len())
		}

		// Random writes with random flushes.
		var flushed bytes.Buffer
		writeAll(t, skipWriter(t, &flushed, level), rand.New(rand.NewPCG(3, uint64(level+5))), data, 70000, 0.05)
		checkStream(t, flushed.Bytes(), data, false)

		// A Flush in the middle of the long random run (and one 5 bytes
		// later), then the rest.
		var mid bytes.Buffer
		z = skipWriter(t, &mid, level)
		cut := 300<<10 + writerChunk/2 + 12345
		for _, part := range [][]byte{data[:cut], data[cut : cut+5], data[cut+5:]} {
			if _, err := z.Write(part); err != nil {
				t.Fatal(err)
			}
			if err := z.Flush(); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		checkStream(t, mid.Bytes(), data, false)
	}
}

// On compressible data the shortcut changes nothing: the stream (several
// chunks) is the one written with it off.
func TestWriterSkipIncompressibleCompressible(t *testing.T) {
	data := streamData(12, writerChunk+(300<<10))
	for _, level := range []int{1, 4, 6, 9, 11} {
		if testing.Short() && level != 1 && level != 6 {
			continue
		}
		var off, on bytes.Buffer
		writeAll(t, mustWriter(t, &off, level), rand.New(rand.NewPCG(1, 1)), data, 50000, 0)
		writeAll(t, skipWriter(t, &on, level), rand.New(rand.NewPCG(1, 1)), data, 50000, 0)
		if !bytes.Equal(on.Bytes(), off.Bytes()) {
			t.Fatalf("level %d: compressible stream differs with the shortcut on (%d vs %d bytes)", level,
				on.Len(), off.Len())
		}
	}
}

// The whole-buffer Compressor with the shortcut on: the output (header,
// stored blocks, trailer) decodes, at the exact buffer size and not one
// byte less; on compressible data it is the shortcut-off output.
func TestCompressorSkipIncompressible(t *testing.T) {
	data := skipStreamData()
	text := streamData(13, 600<<10)
	for _, level := range []int{1, 3, 6, 9, 10} {
		c, err := pkg.NewCompressor(level)
		if err != nil {
			t.Fatal(err)
		}
		ref, _ := pkg.NewCompressor(level)
		var s skipSetter = c
		s.SetSkipIncompressible(true)
		if !s.SkipIncompressible() {
			t.Fatal("SetSkipIncompressible(true) did not turn it on")
		}
		for _, src := range [][]byte{data, data[:300<<10+20000], text} {
			dst := make([]byte, c.CompressBound(len(src)))
			n, err := c.Compress(dst, src)
			if err != nil {
				t.Fatalf("level %d: %v", level, err)
			}
			checkStream(t, dst[:n], src, false)
			want := make([]byte, ref.CompressBound(len(src)))
			k, _ := ref.Compress(want, src)
			if len(src) == len(text) && !bytes.Equal(dst[:n], want[:k]) {
				t.Fatalf("level %d: compressible data differs with the shortcut on", level)
			}
			if n > k+k/1000+64 {
				t.Fatalf("level %d: %d bytes with the shortcut, %d without", level, n, k)
			}
			if m, err := c.Compress(dst[:n], src); m != n || err != nil {
				t.Fatalf("level %d: exact-size buffer gave %d, %v", level, m, err)
			}
			if m, err := c.Compress(dst[:n-1], src); err == nil {
				t.Fatalf("level %d: one byte short gave %d bytes", level, m)
			}
		}
	}
}

// skipModeSetter is SetSkipIncompressibleMode's methods, which the Writers
// and Compressors of flate, gzip and zlib all have.
type skipModeSetter interface {
	SetSkipIncompressibleMode(m flate.SkipMode)
	SkipIncompressibleMode() flate.SkipMode
}

// The modes on the Compressor and the Writer: each reads back (an
// unknown one as SkipOff), SetSkipIncompressible agrees, every stream
// decodes, SkipFast stores the random runs (the output is at most a few
// percent above SkipSafe's), and a Writer keeps the mode across Reset.
func TestSkipIncompressibleModes(t *testing.T) {
	data := skipStreamData()
	for _, level := range []int{1, 6, 9} {
		c, err := pkg.NewCompressor(level)
		if err != nil {
			t.Fatal(err)
		}
		var s skipModeSetter = c
		sizes := map[flate.SkipMode]int{}
		for _, m := range []flate.SkipMode{flate.SkipFast, flate.SkipSafe, flate.SkipOff, flate.SkipFast + 1, flate.SkipFast} {
			s.SetSkipIncompressibleMode(m)
			want := m
			if m > flate.SkipFast {
				want = flate.SkipOff
			}
			if got := s.SkipIncompressibleMode(); got != want {
				t.Fatalf("level %d: SetSkipIncompressibleMode(%d): mode %d", level, m, got)
			}
			if on := c.SkipIncompressible(); on != (want != flate.SkipOff) {
				t.Fatalf("level %d mode %d: SkipIncompressible() = %v", level, want, on)
			}
			dst := make([]byte, c.CompressBound(len(data)))
			n, err := c.Compress(dst, data)
			if err != nil {
				t.Fatalf("level %d mode %d: %v", level, want, err)
			}
			checkStream(t, dst[:n], data, false)
			sizes[want] = n
		}
		if sizes[flate.SkipFast] > sizes[flate.SkipSafe]+sizes[flate.SkipSafe]/50 {
			t.Fatalf("level %d: %d bytes with SkipFast, %d with SkipSafe", level, sizes[flate.SkipFast], sizes[flate.SkipSafe])
		}
		c.SetSkipIncompressible(true)
		if s.SkipIncompressibleMode() != flate.SkipSafe {
			t.Fatalf("level %d: SetSkipIncompressible(true): mode %d", level, s.SkipIncompressibleMode())
		}

		var b bytes.Buffer
		z := mustWriter(t, &b, level)
		zs := z.(skipModeSetter)
		if zs.SkipIncompressibleMode() != flate.SkipOff {
			t.Fatalf("level %d: a new Writer's mode is %d", level, zs.SkipIncompressibleMode())
		}
		zs.SetSkipIncompressibleMode(flate.SkipFast)
		for range 2 {
			b.Reset()
			if _, err := z.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			checkStream(t, b.Bytes(), data, false)
			if b.Len() > sizes[flate.SkipFast]+sizes[flate.SkipFast]/50 {
				t.Fatalf("level %d: Writer with SkipFast: %d bytes, the Compressor's %d", level, b.Len(), sizes[flate.SkipFast])
			}
			z.Reset(&b)
			if zs.SkipIncompressibleMode() != flate.SkipFast {
				t.Fatalf("level %d: Reset changed the mode to %d", level, zs.SkipIncompressibleMode())
			}
		}
	}
}

// The shortcut turned on, then off again on the same Writer and
// Compressor: the output is that of a new one (libdeflate's, for a Writer
// whose total input is at most 1 MiB).
func TestWriterSkipIncompressibleOnThenOff(t *testing.T) {
	data := skipStreamData()[:writerChunk]
	for _, level := range []int{1, 6, 10} {
		var fresh bytes.Buffer
		writeAll(t, mustWriter(t, &fresh, level), rand.New(rand.NewPCG(1, 1)), data, len(data), 0)

		var b bytes.Buffer
		z := skipWriter(t, &b, level)
		writeAll(t, z, rand.New(rand.NewPCG(1, 1)), data, len(data), 0)
		if bytes.Equal(b.Bytes(), fresh.Bytes()) {
			t.Fatalf("level %d: the shortcut did not change the output", level)
		}
		z.(skipSetter).SetSkipIncompressible(false)
		b.Reset()
		z.Reset(&b)
		writeAll(t, z, rand.New(rand.NewPCG(1, 1)), data, len(data), 0)
		if !bytes.Equal(b.Bytes(), fresh.Bytes()) {
			t.Fatalf("level %d: Writer output after turning the shortcut off differs from a new Writer's", level)
		}

		c, _ := pkg.NewCompressor(level)
		ref, _ := pkg.NewCompressor(level)
		dst := make([]byte, c.CompressBound(len(data)))
		want := make([]byte, c.CompressBound(len(data)))
		k, _ := ref.Compress(want, data)
		c.SetSkipIncompressible(true)
		c.Compress(dst, data)
		c.SetSkipIncompressible(false)
		if n, _ := c.Compress(dst, data); !bytes.Equal(dst[:n], want[:k]) {
			t.Fatalf("level %d: Compressor output after turning the shortcut off differs from a new one's", level)
		}
	}
}

// TestWriterSkipSharedFileInSync checks that the three copies of this file
// differ only in the package clause and the import of pkg.
func TestWriterSkipSharedFileInSync(t *testing.T) {
	norm := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "package ") || strings.HasPrefix(l, "\tpkg \"") {
				continue
			}
			lines = append(lines, l)
		}
		return strings.Join(lines, "\n")
	}
	me := norm("writer_skip_test.go")
	for _, other := range []string{"flate", "gzip", "zlib"} {
		if norm(filepath.Join("..", other, "writer_skip_test.go")) != me {
			t.Errorf("../%s/writer_skip_test.go is out of sync with this copy", other)
		}
	}
}
