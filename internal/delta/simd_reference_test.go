package delta

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
	"unsafe"
)

// These tests compare the architecture kernels (NEON assembly on arm/arm64,
// the generic code elsewhere) with the portable references in reference.go.
// On amd64 they are trivially equal; they earn their keep when CI runs them
// on arm64 and under QEMU for arm (GOARM=7).

// guardSize is the number of canary bytes placed after each buffer to catch a
// kernel that reads or writes past nblocks.
const guardSize = 256

const canary = 0xA5

// kernelBuffers holds src/dst/mask with trailing canaries.
type kernelBuffers struct {
	src, dst, mask []byte // full allocations, canaries included
	nblocks        int
}

func newKernelBuffers(nblocks int) *kernelBuffers {
	n := nblocks * blockSize
	kb := &kernelBuffers{
		src:     make([]byte, n+guardSize),
		dst:     make([]byte, n+guardSize),
		mask:    make([]byte, nblocks+guardSize),
		nblocks: nblocks,
	}
	for _, b := range [][]byte{kb.src[n:], kb.dst[n:], kb.mask[nblocks:]} {
		for i := range b {
			b[i] = canary
		}
	}
	return kb
}

func (kb *kernelBuffers) clone() *kernelBuffers {
	return &kernelBuffers{
		src:     bytes.Clone(kb.src),
		dst:     bytes.Clone(kb.dst),
		mask:    bytes.Clone(kb.mask),
		nblocks: kb.nblocks,
	}
}

func ptr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

// checkKernelAgreement runs both implementations of compareAndCopyBlocks and
// hasAnyChange on identical copies of kb and reports any divergence.
func checkKernelAgreement(t *testing.T, kb *kernelBuffers) {
	t.Helper()
	n := kb.nblocks * blockSize

	wantChange := hasAnyChangeRef(ptr(kb.dst), ptr(kb.src), kb.nblocks)
	if got := hasAnyChange(ptr(kb.dst), ptr(kb.src), kb.nblocks); got != wantChange {
		t.Fatalf("hasAnyChange = %v, reference = %v (nblocks=%d)", got, wantChange, kb.nblocks)
	}

	ref, simd := kb.clone(), kb.clone()
	compareAndCopyBlocksRef(ptr(ref.dst), ptr(ref.src), ref.mask[:kb.nblocks], kb.nblocks)
	compareAndCopyBlocks(ptr(simd.dst), ptr(simd.src), simd.mask[:kb.nblocks], kb.nblocks)

	// The kernels only promise mask != 0 for a changed block.
	for i := range kb.nblocks {
		if (simd.mask[i] != 0) != (ref.mask[i] != 0) {
			t.Fatalf("mask[%d] = %d, reference = %d (nblocks=%d)", i, simd.mask[i], ref.mask[i], kb.nblocks)
		}
	}
	// After the call dst must equal src over the compared range.
	if !bytes.Equal(simd.dst[:n], simd.src[:n]) {
		i := firstDiff(simd.dst[:n], simd.src[:n])
		t.Fatalf("dst differs from src at byte %d after compareAndCopyBlocks (nblocks=%d)", i, kb.nblocks)
	}
	// src is read-only.
	if !bytes.Equal(simd.src, kb.src) {
		t.Fatalf("compareAndCopyBlocks modified src at byte %d", firstDiff(simd.src, kb.src))
	}
	// Nothing may be touched past the end.
	for name, b := range map[string][]byte{"dst": simd.dst[n:], "mask": simd.mask[kb.nblocks:]} {
		for i, v := range b {
			if v != canary {
				t.Fatalf("%s overrun: guard byte %d = %#x (nblocks=%d)", name, i, v, kb.nblocks)
			}
		}
	}
}

func firstDiff(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// blockCounts covers empty input, sizes around the kernels' unrolling and
// prefetch distances, and one full reMarkable 2 frame.
var blockCounts = []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 15, 16, 17, 63, 64, 65, 1872 * 1404 * 4 / blockSize}

func TestSIMDMatchesReference_Patterns(t *testing.T) {
	patterns := map[string]func(src, dst []byte, rng *rand.Rand){
		"identical": func(src, dst []byte, _ *rand.Rand) {},
		"all_different": func(src, dst []byte, _ *rand.Rand) {
			for i := range dst {
				dst[i] = ^src[i]
			}
		},
		"first_byte": func(src, dst []byte, _ *rand.Rand) { dst[0] ^= 1 },
		"last_byte":  func(src, dst []byte, _ *rand.Rand) { dst[len(dst)-1] ^= 0x80 },
		// Kernels process 128-byte blocks as two 64-byte halves.
		"half_boundaries": func(src, dst []byte, _ *rand.Rand) {
			for off := 63; off < len(dst); off += 64 {
				dst[off] ^= 0xFF
				if off+1 < len(dst) {
					dst[off+1] ^= 0xFF
				}
			}
		},
		"every_other_block": func(src, dst []byte, _ *rand.Rand) {
			for off := 0; off < len(dst); off += 2 * blockSize {
				dst[off+77] ^= 0x10
			}
		},
		"sparse_random": func(src, dst []byte, rng *rand.Rand) {
			for range max(1, len(dst)/4096) {
				dst[rng.IntN(len(dst))] ^= byte(1 + rng.IntN(255))
			}
		},
	}

	for _, nblocks := range blockCounts {
		for name, mutate := range patterns {
			t.Run(fmt.Sprintf("%s/%d", name, nblocks), func(t *testing.T) {
				rng := rand.New(rand.NewPCG(uint64(nblocks), 42))
				kb := newKernelBuffers(nblocks)
				n := nblocks * blockSize
				for i := range n {
					kb.src[i] = byte(rng.Uint32())
				}
				copy(kb.dst[:n], kb.src[:n])
				if n > 0 {
					mutate(kb.src[:n], kb.dst[:n], rng)
				}
				checkKernelAgreement(t, kb)
			})
		}
	}
}

// TestSIMDMatchesReference_EveryByte flips each byte of a few blocks in turn,
// so a kernel that ignores any lane or byte position is caught.
func TestSIMDMatchesReference_EveryByte(t *testing.T) {
	const nblocks = 3
	n := nblocks * blockSize
	for pos := range n {
		kb := newKernelBuffers(nblocks)
		for i := range n {
			kb.src[i] = byte(i * 7)
		}
		copy(kb.dst[:n], kb.src[:n])
		kb.dst[pos] ^= 0x01
		checkKernelAgreement(t, kb)
	}
}

// FuzzCompareAndCopyBlocks lets the fuzzer pick buffer contents and a sparse
// set of differences.
func FuzzCompareAndCopyBlocks(f *testing.F) {
	f.Add([]byte{}, []byte{})
	f.Add(bytes.Repeat([]byte{0xFF}, 300), []byte{0, 1, 64, 127, 128, 255})
	f.Add(bytes.Repeat([]byte{1, 2, 3}, 1000), []byte{10, 200, 33, 63, 64})

	f.Fuzz(func(t *testing.T, content []byte, flips []byte) {
		nblocks := min(len(content)/blockSize, 256)
		n := nblocks * blockSize
		kb := newKernelBuffers(nblocks)
		copy(kb.src[:n], content)
		copy(kb.dst[:n], content)
		if n > 0 {
			for i, fl := range flips {
				pos := (int(fl) + i*131) % n
				kb.dst[pos] ^= fl | 1
			}
		}
		checkKernelAgreement(t, kb)
	})
}

// FuzzDeltaRoundTrip drives the encoder with fuzzer-chosen edits and decodes
// every frame with the client's rules (decodeStream in roundtrip_test.go):
// the reconstructed framebuffer must match the server's after each frame.
//
// Each 4-byte group of ops is one edit: 2 bytes of pixel position, 1 byte of
// run length (in units of 16 pixels, so long runs are exercised), 1 byte of
// value.
func FuzzDeltaRoundTrip(f *testing.F) {
	f.Add([]byte{0, 0, 1, 0x20})
	f.Add([]byte{0x10, 0x00, 0xFF, 0x00, 0x10, 0x00, 0xFF, 0xFF, 0, 0, 0, 0})
	f.Add(bytes.Repeat([]byte{0x7F, 0x01, 0x03, 0x42}, 20))

	const width, height = 256, 128 // 32,768 pixels: long runs and multi-block frames
	const frameSize = width * height * 4

	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 4*64 {
			ops = ops[:4*64]
		}
		enc := NewEncoder(DefaultThreshold)
		dec := newDecodeStream(t, frameSize)
		frame := newPageFrame(frameSize)

		var wire bytes.Buffer
		encodeAndCheck := func(step int) {
			wire.Reset()
			if _, err := enc.EncodeWithSize(frame, &wire); err != nil {
				t.Fatalf("step %d: encode: %v", step, err)
			}
			dec.feed(wire.Bytes())
			if !bytes.Equal(dec.frame, frame) {
				t.Fatalf("step %d: client frame differs from server frame at byte %d",
					step, firstDiff(dec.frame, frame))
			}
		}

		encodeAndCheck(0)
		for i := 0; i+4 <= len(ops); i += 4 {
			pixel := int(ops[i]) | int(ops[i+1])<<8
			length := (int(ops[i+2]) + 1) * 16
			v := ops[i+3]
			for p := pixel; p < pixel+length && p < width*height; p++ {
				off := p * 4
				frame[off], frame[off+1], frame[off+2], frame[off+3] = v, v, v, 0xFF
			}
			encodeAndCheck(i/4 + 1)
		}
	})
}
