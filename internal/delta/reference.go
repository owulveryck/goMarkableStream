package delta

import "unsafe"

// Portable reference implementations of the block kernels.
//
// They are compiled on every architecture: the generic build uses them
// directly, and on arm/arm64 the tests compare the NEON assembly against them
// (see simd_reference_test.go), so an assembly change that alters the result
// fails CI instead of corrupting the stream on a tablet.

// compareAndCopyBlocksRef compares src to dst in 128-byte blocks, copies the
// differing bytes src→dst, and sets mask[i] to 1 when block i differs, 0
// otherwise.
func compareAndCopyBlocksRef(dst, src unsafe.Pointer, mask []byte, nblocks int) {
	for i := range nblocks {
		off := i * blockSize
		changed := byte(0)
		for j := 0; j < blockSize; j += 8 {
			curr := *(*uint64)(unsafe.Add(src, off+j))
			prev := *(*uint64)(unsafe.Add(dst, off+j))
			if curr != prev {
				changed = 1
				*(*uint64)(unsafe.Add(dst, off+j)) = curr
			}
		}
		mask[i] = changed
	}
}

// hasAnyChangeRef reports whether the first nblocks 128-byte blocks of dst and
// src differ anywhere.
func hasAnyChangeRef(dst, src unsafe.Pointer, nblocks int) bool {
	numQwords := nblocks * blockSize / 8
	for i := range numQwords {
		offset := i * 8
		if *(*uint64)(unsafe.Add(src, offset)) != *(*uint64)(unsafe.Add(dst, offset)) {
			return true
		}
	}
	return false
}
