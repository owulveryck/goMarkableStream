//go:build linux && arm64

package remarkable

import (
	"fmt"
	"os"
)

// getFramePointer locates the BGRA framebuffer in xochitl's memory for RMPP.
//
// RMPP uses a DRM/GPU stack (/dev/dri/card0) alongside anonymous rw-p regions
// containing glibc mmap chunks for Qt's QImage backing buffers and e-ink
// waveform state buffers. On firmware 3.29.1.0+, multiple /dev/dri/card0 groups
// exist and the mapping immediately after the last /dev/dri/card0 is a 4-byte/px
// e-ink waveform buffer rather than the BGRA framebuffer, while the real BGRA
// framebuffer lives after an earlier /dev/dri/card0 group inside a multi-chunk
// anonymous rw-p mapping.
func getFramePointer(pid string) (int64, error) {
	mapsFile, err := os.Open(fmt.Sprintf("/proc/%s/maps", pid))
	if err != nil {
		return 0, fmt.Errorf("cannot open maps file: %w", err)
	}
	defer mapsFile.Close()

	mappings, err := parseProcMaps(mapsFile)
	if err != nil {
		return 0, fmt.Errorf("failed to parse maps file: %w", err)
	}

	memFile, err := os.Open(fmt.Sprintf("/proc/%s/mem", pid))
	if err != nil {
		return 0, fmt.Errorf("cannot open memory file: %w", err)
	}
	defer memFile.Close()

	// The stored framebuffer can be wider than the visible screen (the Paper
	// Pro Move pads each row), so search for the storage size.
	storageSize := int64(FramebufferStorageWidth * ScreenHeight * BytesPerPixelBGRA)
	return findFramePointer(mappings, memFile, storageSize)
}
