package zstd

import (
	"bytes"
	"runtime"
	"sync/atomic"
	"testing"
)

// An idle Decoder must not keep the output of its last DecodeAll alive: its
// contexts are pooled, and the DecodeTo decoder lives as long as the process.
func TestDecodeAllDropsOutput(t *testing.T) {
	src := bytes.Repeat([]byte("fastcompress keeps no output "), 300_000) // > 8 MiB
	enc, err := NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	dict := bytes.Repeat([]byte("a raw content dictionary "), 100)
	for _, tc := range []struct {
		name string
		enc  []EOption
		dec  []DOption
	}{
		{name: "plain"},
		{name: "dict", enc: []EOption{WithEncoderDictRaw(1, dict)}, dec: []DOption{WithDecoderDictRaw(1, dict)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := enc
			if tc.enc != nil {
				if e, err = NewWriter(nil, tc.enc...); err != nil {
					t.Fatal(err)
				}
			}
			frame := e.EncodeAll(src, nil)
			d, err := NewReader(nil, append([]DOption{WithDecoderConcurrency(1)}, tc.dec...)...)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()

			var freed atomic.Bool
			func() {
				out, err := d.DecodeAll(frame, nil)
				if err != nil || !bytes.Equal(out, src) {
					t.Fatalf("DecodeAll: err=%v, equal=%v", err, bytes.Equal(out, src))
				}
				runtime.AddCleanup(&out[0], func(struct{}) { freed.Store(true) }, struct{}{})
			}()
			for i := 0; i < 10 && !freed.Load(); i++ {
				runtime.GC()
				runtime.Gosched()
			}
			if !freed.Load() {
				t.Fatal("the Decoder keeps the output of DecodeAll alive")
			}
			// The context still decodes after its buffers were dropped.
			if out, err := d.DecodeAll(frame, nil); err != nil || !bytes.Equal(out, src) {
				t.Fatalf("second DecodeAll: err=%v, equal=%v", err, bytes.Equal(out, src))
			}
		})
	}
}
