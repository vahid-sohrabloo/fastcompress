package zlib_test

import (
	"bytes"
	stdzlib "compress/zlib"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/flate"
	"github.com/vahid-sohrabloo/fastcompress/zlib"
)

func tableSample(i int) []byte {
	var b strings.Builder
	for j := range 20 + i%30 {
		fmt.Fprintf(&b, `{"id":%d,"name":"user-%d","active":%v,"score":%d.%d},`, i*31+j, i^j, j%3 == 0, j*7%100, i%10)
	}
	return []byte(b.String())
}

func trainTable(t testing.TB) *flate.HuffmanTable {
	var samples [][]byte
	for i := range 50 {
		samples = append(samples, tableSample(i))
	}
	h, err := flate.TrainHuffmanTable(samples)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func inflate(t testing.TB, b []byte) []byte {
	zr, err := stdzlib.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The Compressor and the Writer, also after Reset, write the same bytes with
// a table, also with one that was saved and loaded, other ones than without,
// and they decode.
func TestHuffmanTable(t *testing.T) {
	h := trainTable(t)
	saved, err := h.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	loaded := new(flate.HuffmanTable)
	if err := loaded.UnmarshalBinary(saved); err != nil {
		t.Fatal(err)
	}
	c, _ := zlib.NewCompressor(zlib.BestSpeed)
	c.SetHuffmanTable(h)
	plain, _ := zlib.NewCompressor(zlib.BestSpeed)
	plain.SetSmallInputTuning(true)
	zw, _ := zlib.NewWriterLevel(nil, zlib.BestSpeed)
	zw.SetHuffmanTable(loaded)
	if err := loaded.UnmarshalBinary(saved[1:]); err == nil {
		t.Fatal("bad data accepted")
	}
	for i := range 20 {
		in := tableSample(1000 + i)
		want, _ := c.AppendCompress(nil, in)
		if !bytes.Equal(inflate(t, want), in) {
			t.Fatal("wrong output")
		}
		if p, _ := plain.AppendCompress(nil, in); bytes.Equal(p, want) {
			t.Fatal("table not used")
		}
		var buf bytes.Buffer
		zw.Reset(&buf)
		zw.Write(in)
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), want) {
			t.Fatal("Writer and Compressor differ")
		}
	}
}

func TestAdaptiveHuffman(t *testing.T) {
	zw, _ := zlib.NewWriterLevel(nil, zlib.BestSpeed)
	zw.SetAdaptiveHuffman(true)
	plain, _ := zlib.NewCompressor(zlib.BestSpeed)
	plain.SetSmallInputTuning(true)
	used := 0
	for i := range 100 {
		in := tableSample(i)
		var buf bytes.Buffer
		zw.Reset(&buf)
		zw.Write(in)
		zw.Close()
		if !bytes.Equal(inflate(t, buf.Bytes()), in) {
			t.Fatal("wrong output")
		}
		if p, _ := plain.AppendCompress(nil, in); !bytes.Equal(p, buf.Bytes()) {
			used++
		}
	}
	if used < 80 {
		t.Fatalf("table used for %d of 100 streams", used)
	}
}
