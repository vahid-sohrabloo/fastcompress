package zstd

import (
	"bytes"
	"fmt"
)

// A frame built from one buffer that only grows: each WriteStable passes
// all of the frame's input so far, and the Encoder compresses it from the
// buffer without copying it. The buffer has its final capacity from the
// start, so that append never moves it.
func ExampleEncoder_WriteStable() {
	var out bytes.Buffer
	enc, _ := NewWriter(&out)

	buf := make([]byte, 0, 1<<20)
	for i := 0; i < 1000; i++ {
		buf = fmt.Appendf(buf, "record %d: some text\n", i)
		if i%100 == 99 {
			if err := enc.WriteStable(buf); err != nil {
				panic(err)
			}
		}
	}
	if err := enc.Close(); err != nil {
		panic(err)
	}

	dec, _ := NewReader(nil)
	got, err := dec.DecodeAll(out.Bytes(), nil)
	fmt.Println(bytes.Equal(got, buf), err)
	// Output: true <nil>
}
