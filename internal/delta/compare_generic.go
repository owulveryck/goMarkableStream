//go:build !arm64 && (!arm || nosimd)

package delta

import "unsafe"

// compareAndCopyBlocks is the portable fallback for platforms without NEON.
func compareAndCopyBlocks(dst, src unsafe.Pointer, mask []byte, nblocks int) {
	compareAndCopyBlocksRef(dst, src, mask, nblocks)
}
