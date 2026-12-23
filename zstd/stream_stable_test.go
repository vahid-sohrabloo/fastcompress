package zstd

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
)

// stableCrefArgs returns the `cref stream -stable-in 1` arguments that
// stream n bytes as sc describes (C: one ZSTD_inBuffer growing by each
// chunk, ZSTD_c_stableInBuffer set).
func stableCrefArgs(sc streamCase, n int) []string {
	var cs, fl []string
	for i, c := range sc.chunks(n) {
		cs = append(cs, strconv.Itoa(c))
		if sc.flushAfter(i) {
			fl = append(fl, strconv.Itoa(i))
		}
	}
	if len(cs) == 0 {
		cs = []string{"0"}
	}
	args := []string{"stream", "-stable-in", "1", "-chunks", strings.Join(cs, ","),
		"-level", strconv.Itoa(sc.level), "-checksum", "0"}
	if sc.checksum {
		args[len(args)-1] = "1"
	}
	if len(fl) > 0 {
		args = append(args, "-flush-after", strings.Join(fl, ","))
	}
	if sc.windowLog != 0 {
		args = append(args, "-window-log", strconv.Itoa(int(sc.windowLog)))
	}
	if sc.pledged > 0 {
		args = append(args, "-pledged-size", strconv.FormatInt(sc.pledged, 10))
	}
	return args
}

// stableStream streams src through e with WriteStable, each call passing
// src[:end of chunk], and returns the output and the first error.
func stableStream(e *Encoder, sc streamCase, src []byte) ([]byte, error) {
	var buf bytes.Buffer
	e.ResetContentSize(&buf, sc.pledged)
	pos := 0
	for i, c := range sc.chunks(len(src)) {
		pos += c
		if err := e.WriteStable(src[:pos]); err != nil {
			return buf.Bytes(), err
		}
		if sc.flushAfter(i) {
			if err := e.Flush(); err != nil {
				return buf.Bytes(), err
			}
		}
	}
	err := e.Close()
	return buf.Bytes(), err
}

// stableInputs returns small inputs (below one block, one block and a
// little more, incompressible) and, as "concat", all creftest inputs
// below 1 MiB one after another (about 3.6 MiB: past the windows of
// levels 1 to 7, so the window moves within the caller's buffer).
func stableInputs(t *testing.T) ([]string, map[string][]byte) {
	t.Helper()
	names, inputs := sortedInputs(t)
	var concat []byte
	for _, n := range names {
		if len(inputs[n]) < 1<<20 {
			concat = append(concat, inputs[n]...)
		}
	}
	m := map[string][]byte{"concat": concat}
	keep := []string{"concat"}
	for _, n := range []string{"zstd-format.md", "text128KiB+1", "random200KiB"} {
		m[n] = inputs[n]
		keep = append(keep, n)
	}
	return keep, m
}

// TestCrefStreamStable checks WriteStable against `cref stream -stable-in
// 1` at levels 1, 3, 7 and 19: one buffer growing by 64 KiB chunks, by
// random chunks with a flush after every 7th, by 1000-byte chunks with a
// flush after each (small inputs), and with the content size pledged. One
// Encoder per level is reused across all runs.
func TestCrefStreamStable(t *testing.T) {
	names, inputs := stableInputs(t)
	for _, level := range []int{1, 3, 7, 19} {
		e := newTestEncoder(t, WithEncoderZstdLevel(level), WithEncoderCRC(true))
		for _, name := range names {
			src := inputs[name]
			cases := []streamCase{
				{level: level, checksum: true, chunk: 64 << 10},
				{level: level, checksum: true, flushEvery: 7},
				{level: level, checksum: true, chunk: 64 << 10, pledged: int64(len(src))},
			}
			if len(src) < 1<<20 {
				cases = append(cases, streamCase{level: level, checksum: true, chunk: 1000, flushEvery: 1})
			}
			if level == 19 && name == "concat" {
				cases = cases[:1] // slow in C and Go
			}
			for _, sc := range cases {
				got, err := stableStream(e, sc, src)
				if err != nil {
					t.Fatalf("%v %s: %v", sc, name, err)
				}
				want := creftest.Run(t, src, stableCrefArgs(sc, len(src))...)
				if !bytes.Equal(got, want) {
					t.Fatalf("%v %s: WriteStable output differs from C (Go %d bytes, C %d bytes)%s", sc, name, len(got), len(want), firstDiff(got, want))
				}
				dec, err := decodeAllFull(got)
				if err != nil || !bytes.Equal(dec, src) {
					t.Fatalf("%v %s: round trip failed: %v", sc, name, err)
				}
			}
		}
	}
}

// decodeAllFull decodes a frame with a fresh Decoder.
func decodeAllFull(frame []byte) ([]byte, error) {
	d, err := NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.DecodeAll(frame, nil)
}

// TestCrefStreamStableDict covers WriteStable with a dictionary (trained
// and raw content) at levels 1 and 3, against C with the same dictionary.
func TestCrefStreamStableDict(t *testing.T) {
	_, inputs := stableInputs(t)
	src := inputs["concat"][:1<<20]
	dicts := testDicts(t)
	for _, d := range []dictCase{dicts[0], dicts[2]} { // trained, raw content
		dargs := d.crefArgs(t)
		for _, level := range []int{1, 3} {
			e := newTestEncoder(t, WithEncoderZstdLevel(level), WithEncoderCRC(true), d.option())
			for _, v := range []struct {
				sc streamCase
				n  int
			}{
				{streamCase{level: level, checksum: true, flushEvery: 3}, len(src)},
				{streamCase{level: level, checksum: true, chunk: 50000, pledged: int64(len(src))}, len(src)},
				{streamCase{level: level, checksum: true, chunk: 1000}, 20000},
			} {
				got, err := stableStream(e, v.sc, src[:v.n])
				if err != nil {
					t.Fatalf("%s %v: %v", d.name, v.sc, err)
				}
				want := creftest.Run(t, src[:v.n], append(stableCrefArgs(v.sc, v.n), dargs...)...)
				sameFrames(t, d, got, want)
			}
		}
	}
}

// TestCrefStreamStableWorkers covers WriteStable with WithConcurrentBlocks
// (C: zstdmt, which copies the input as in buffered mode) against C with
// two workers.
func TestCrefStreamStableWorkers(t *testing.T) {
	_, inputs := stableInputs(t)
	src := inputs["concat"]
	e := newTestEncoder(t, WithEncoderZstdLevel(3), WithEncoderCRC(true), WithWindowSize(1<<17),
		WithConcurrentBlocks(true), WithEncoderConcurrency(3))
	for _, sc := range []streamCase{
		{level: 3, windowLog: 17, checksum: true, chunk: 64 << 10},
		{level: 3, windowLog: 17, checksum: true, flushEvery: 5},
	} {
		got, err := stableStream(e, sc, src)
		if err != nil {
			t.Fatalf("%v: %v", sc, err)
		}
		want := creftest.Run(t, src, append(stableCrefArgs(sc, len(src)), "-workers", "2")...)
		if !bytes.Equal(got, want) {
			t.Fatalf("%v: WriteStable output differs from C (Go %d bytes, C %d bytes)%s", sc, len(got), len(want), firstDiff(got, want))
		}
	}
}

// TestStreamStableContract checks the errors of WriteStable's contract and
// that breaking the unchecked part (changing bytes already passed) neither
// panics nor reads out of bounds.
func TestStreamStableContract(t *testing.T) {
	_, inputs := stableInputs(t)
	src := inputs["concat"][:1<<20]
	e := newTestEncoder(t, WithEncoderLevel(SpeedDefault))
	var out bytes.Buffer
	for _, tc := range []struct {
		name string
		run  func() error
		want error
	}{
		{"other buffer", func() error {
			if err := e.WriteStable(src[:300000]); err != nil {
				return err
			}
			return e.WriteStable(bytes.Clone(src[:400000]))
		}, errStableInput},
		{"other buffer before the first block", func() error {
			if err := e.WriteStable(src[:1000]); err != nil {
				return err
			}
			return e.WriteStable(bytes.Clone(src[:2000]))
		}, errStableInput},
		{"other buffer reaching the first block", func() error {
			if err := e.WriteStable(src[:1000]); err != nil {
				return err
			}
			return e.WriteStable(bytes.Clone(src[:200000]))
		}, errStableInput},
		{"other capacity", func() error {
			if err := e.WriteStable(src[:300000]); err != nil {
				return err
			}
			return e.WriteStable(src[:400000:400000])
		}, errStableInput},
		{"shorter", func() error {
			if err := e.WriteStable(src[:300000]); err != nil {
				return err
			}
			return e.WriteStable(src[:200000])
		}, errSrcSizeWrong},
		{"Write after WriteStable", func() error {
			if err := e.WriteStable(src[:1000]); err != nil {
				return err
			}
			_, err := e.Write(src[1000:2000])
			return err
		}, errStableMixed},
		{"ReadFrom after WriteStable", func() error {
			if err := e.WriteStable(src[:1000]); err != nil {
				return err
			}
			_, err := e.ReadFrom(bytes.NewReader(src[1000:2000]))
			return err
		}, errStableMixed},
		{"WriteStable after Write", func() error {
			if _, err := e.Write(src[:1000]); err != nil {
				return err
			}
			return e.WriteStable(src[:2000])
		}, errStableMixed},
	} {
		e.Reset(&out)
		if err := tc.run(); !errors.Is(err, tc.want) {
			t.Fatalf("%s: got %v, want %v", tc.name, err, tc.want)
		}
		if err := e.Close(); !errors.Is(err, tc.want) {
			t.Fatalf("%s: Close: got %v, want the sticky %v", tc.name, err, tc.want)
		}
	}

	// After an error, Reset makes the Encoder usable again, and a frame
	// may use another buffer than the previous frame.
	for range 2 {
		buf := bytes.Clone(src)
		out.Reset()
		e.Reset(&out)
		for n := 100000; n <= len(buf); n += 100000 {
			if err := e.WriteStable(buf[:n]); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.Close(); err != nil {
			t.Fatal(err)
		}
		if dec, err := decodeAllFull(out.Bytes()); err != nil || !bytes.Equal(dec, buf[:len(buf)/100000*100000]) {
			t.Fatalf("round trip after Reset failed: %v", err)
		}
	}

	// Changing bytes already passed: the output is undefined but the
	// Encoder must neither panic nor fail.
	buf := bytes.Clone(src)
	out.Reset()
	e.Reset(&out)
	for n := 50000; n <= len(buf); n += 50000 {
		if err := e.WriteStable(buf[:n]); err != nil {
			t.Fatal(err)
		}
		for i := range n {
			buf[i] ^= byte(i*7 + n) // overwrite everything passed so far
		}
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	_, _ = decodeAllFull(out.Bytes()) // any result; it must not panic either
}
