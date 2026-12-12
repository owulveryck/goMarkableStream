package delta

import "unsafe"

// checksumChanged computes a 128-bit additive checksum of buf and compares
// it with the stored checksum at prevChecksum. Returns true if changed
// (updating prevChecksum), false if unchanged.
//
// The lanes are summed, not XORed: with XOR, two identical qwords in the same
// lane of a block cancel out, so a uniform stroke covering 8 aligned pixels on
// a white page left the checksum unchanged and the stroke was never streamed
// (ARM32 idle detection, RM2). A 64-bit add costs the same as a 64-bit XOR on
// ARM32 (ADDS+ADC vs EOR+EOR).
//
// Generic implementation using uint64 operations.
func checksumChanged(buf unsafe.Pointer, nblocks int, prevChecksum unsafe.Pointer) bool {
	var accLo, accHi uint64

	for b := range nblocks {
		base := b * blockSize
		for i := 0; i < blockSize; i += 16 {
			off := base + i
			accLo += *(*uint64)(unsafe.Add(buf, off))
			accHi += *(*uint64)(unsafe.Add(buf, off+8))
		}
		// Rotate left by 8 bits (1 byte) for position dependence
		newLo := (accLo << 8) | (accHi >> 56)
		newHi := (accHi << 8) | (accLo >> 56)
		accLo = newLo
		accHi = newHi
	}

	prev := (*[2]uint64)(prevChecksum)
	if accLo != prev[0] || accHi != prev[1] {
		prev[0] = accLo
		prev[1] = accHi
		return true
	}
	return false
}
