package adler32

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/cpu"
	"github.com/vahid-sohrabloo/fastcompress/internal/guardmem"
)

// withAsm runs fn with every registered assembly routine on (when the CPU
// supports it) or off, then restores the switches.
func withAsm(t testing.TB, on bool, fn func()) {
	t.Helper()
	routines := cpu.AsmRoutines()
	saved := make([]bool, len(routines))
	for i, r := range routines {
		saved[i] = *r.Use
		*r.Use = on && r.Available()
	}
	defer func() {
		for i, r := range routines {
			*r.Use = saved[i]
		}
	}()
	fn()
}

// checkAsm compares Update with the assembly on and off.
func checkAsm(t *testing.T, a0 uint32, p []byte) {
	t.Helper()
	var on, off uint32
	withAsm(t, true, func() { on = Update(a0, p) })
	withAsm(t, false, func() { off = Update(a0, p) })
	if on != off {
		t.Fatalf("Update(%#x, %d bytes): asm %#x, Go %#x", a0, len(p), on, off)
	}
}

// equivInitials: 1, the maximum reduced halves, values near them, and
// unreduced halves (up to 0xFFFF), which Update takes as C does.
var equivInitials = []uint32{
	1, 0, 65520<<16 | 65520, 65519<<16 | 65520, 65520<<16 | 1, 1<<16 | 65520,
	0xFFFF_FFFF, 0xFFF0_FFFF,
}

// TestAsmEquivLengths: every length 0..1100 at start offsets 0..33, random
// and 0xFF data, fixed and random initial values.
func TestAsmEquivLengths(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	data := make([]byte, 1200)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	ff := make([]byte, 1200)
	for i := range ff {
		ff[i] = 0xFF
	}
	for n := 0; n <= 1100; n++ {
		for off := 0; off <= 33; off++ {
			a0 := equivInitials[(n+off)%len(equivInitials)]
			if off%3 == 0 {
				a0 = r.Uint32()
			}
			checkAsm(t, a0, data[off:off+n])
			checkAsm(t, a0, ff[off:off+n])
		}
	}
}

// TestAsmEquivLarge: several MiB of 0xFF (the largest sums, so the chunk
// limit matters) and of random data, at sizes around multiples of the
// assembly's 5504-byte chunk and of MAX_CHUNK_LEN.
// TestAsmEquivMultipleOfDivisor: sums that are exact multiples of 65521
// before the final reduction, where an off-by-one reciprocal gives 65521
// and not 0.
func TestAsmEquivMultipleOfDivisor(t *testing.T) {
	checkAsm(t, 65520, []byte{1, 0, 0, 0})
	checkAsm(t, 65520<<16|1, []byte{0, 0, 0, 0})
}

func TestAsmEquivLarge(t *testing.T) {
	const size = 6 << 20
	r := rand.New(rand.NewPCG(9, 10))
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	ff := make([]byte, size)
	for i := range ff {
		ff[i] = 0xFF
	}
	sizes := []int{size, size - 1, size - 63, 1 << 20}
	for k := 1; k <= 4; k++ {
		for d := -65; d <= 65; d += 13 {
			sizes = append(sizes, k*5504+d, k*maxChunkLen+d)
		}
	}
	for _, n := range sizes {
		for _, a0 := range equivInitials {
			checkAsm(t, a0, ff[:n])
			checkAsm(t, a0, data[:n])
			checkAsm(t, a0, ff[1:n])
		}
	}
}

// TestAsmGuardPages: buffers ending at, and starting right after, an
// inaccessible page, so a read past either end faults.
func TestAsmGuardPages(t *testing.T) {
	if !guardmem.Real() {
		t.Skip("no guard pages on this platform")
	}
	for _, n := range []int{1, 63, 64, 65, 127, 128, 129, 1000, 5504, 5505, 70000} {
		for _, b := range [][]byte{guardmem.After(t, n), guardmem.Before(t, n)} {
			for i := range b {
				b[i] = 0xFF
			}
			for off := 0; off < 4 && off < n; off++ {
				checkAsm(t, 65520<<16|65520, b[off:])
				checkAsm(t, 1, b[:n-off])
			}
		}
	}
}

func FuzzAdler32AsmEquiv(f *testing.F) {
	f.Add(uint32(1), []byte("hello"))
	f.Add(uint32(65520<<16|65520), make([]byte, 6000))
	f.Add(uint32(0xFFFF_FFFF), make([]byte, 129))
	f.Fuzz(func(t *testing.T, a0 uint32, p []byte) {
		checkAsm(t, a0, p)
	})
}

// BenchmarkUpdate: Update from Init with the assembly on and off.
func BenchmarkUpdate(b *testing.B) {
	p := make([]byte, 1<<20)
	for i := range p {
		p[i] = byte(uint32(i) * 2654435761 >> 13)
	}
	for _, mode := range []struct {
		name string
		on   bool
	}{{"go", false}, {"asm", true}} {
		for _, n := range []int{1, 4, 8, 16, 32, 64, 96, 128, 256, 1024, 4096, 65536, 1 << 20} {
			b.Run(fmt.Sprintf("%s/%d", mode.name, n), func(b *testing.B) {
				withAsm(b, mode.on, func() {
					b.SetBytes(int64(n))
					v := Init
					for b.Loop() {
						v = Update(v, p[:n])
					}
					sink = v
				})
			})
		}
	}
}

var sink uint32
