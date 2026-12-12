//go:build !arm64 && (!arm || nosimd)

package delta

import "unsafe"

// hasAnyChange scans dst and src for any difference without copying.
// Generic fallback for platforms without NEON SIMD.
func hasAnyChange(dst, src unsafe.Pointer, nblocks int) bool {
	return hasAnyChangeRef(dst, src, nblocks)
}
