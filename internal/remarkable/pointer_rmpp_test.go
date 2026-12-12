package remarkable

import (
	"encoding/binary"
	"strings"
	"testing"
)

type sparseMem map[int64][]byte

func (m sparseMem) ReadAt(p []byte, off int64) (int, error) {
	for base, buf := range m {
		end := base + int64(len(buf))
		if off >= base && off+int64(len(p)) <= end {
			copy(p, buf[off-base:])
			return len(p), nil
		}
	}
	return 0, &memReadError{off: off}
}

type memReadError struct{ off int64 }

func (e *memReadError) Error() string { return "unmapped memory read" }

func writeChunkHeader(buf []byte, off int, rawHdr uint64) {
	binary.LittleEndian.PutUint64(buf[off+8:off+16], rawHdr)
}

func fillBGRA(buf []byte, off, size int, b, g, r, a byte) {
	for i := off; i < off+size; i += 4 {
		buf[i+0] = b
		buf[i+1] = g
		buf[i+2] = r
		buf[i+3] = a
	}
}

func TestFindFramePointerFirmware329Layout(t *testing.T) {
	const screenSize = 64 * 1024

	// Reproduces Paper Pro 3.29.1.0 /proc/<pid>/maps:
	// - Earlier /dev/dri/card0 group followed by a multi-chunk anon rw-p region
	//   containing two smaller chunks with 0x...ff2 headers + the real BGRA chunk.
	// - Later /dev/dri/card0 entry followed by a single-chunk waveform buffer
	//   of similar size whose byte[3] is 0x01 instead of 0xFF.
	mapsText := strings.Join([]string{
		"100000-110000 rw-s 00000000 00:06 215 /dev/dri/card0",
		"110000-130000 rw-p 00000000 00:00 0 ",
		"200000-210000 rw-s 00000000 00:06 215 /dev/dri/card0",
		"210000-222000 rw-p 00000000 00:00 0 ",
	}, "\n")

	mappings, err := parseProcMaps(strings.NewReader(mapsText))
	if err != nil {
		t.Fatalf("parseProcMaps failed: %v", err)
	}

	realRegion := make([]byte, 0x20000)
	writeChunkHeader(realRegion, 0x00000, 0x3ff2)
	writeChunkHeader(realRegion, 0x04000, 0x3ff2)
	writeChunkHeader(realRegion, 0x08000, 0x17ff2)
	fillBGRA(realRegion, 0x08010, screenSize, 0xFF, 0xFF, 0xFF, 0xFF)

	wrongRegion := make([]byte, 0x12000)
	writeChunkHeader(wrongRegion, 0x00000, 0x11ff2)
	fillBGRA(wrongRegion, 0x00010, screenSize, 0x9E, 0x00, 0x08, 0x01)

	got, err := findFramePointer(mappings, sparseMem{
		0x110000: realRegion,
		0x210000: wrongRegion,
	}, screenSize)
	if err != nil {
		t.Fatalf("findFramePointer returned error: %v", err)
	}
	if want := int64(0x118010); got != want {
		t.Fatalf("findFramePointer = 0x%x, want 0x%x", got, want)
	}
}

func TestFindFramePointerLegacyLayout(t *testing.T) {
	const screenSize = 64 * 1024

	mapsText := strings.Join([]string{
		"100000-110000 rw-s 00000000 00:06 215 /dev/dri/card0",
		"110000-128000 rw-p 00000000 00:00 0 ",
	}, "\n")

	mappings, err := parseProcMaps(strings.NewReader(mapsText))
	if err != nil {
		t.Fatalf("parseProcMaps failed: %v", err)
	}

	// Legacy glibc page-aligned headers (0x...002)
	region := make([]byte, 0x18000)
	writeChunkHeader(region, 0x00000, 0x4002)
	writeChunkHeader(region, 0x04000, 0x14002)
	fillBGRA(region, 0x04010, screenSize, 0x00, 0x00, 0x00, 0xFF)

	got, err := findFramePointer(mappings, sparseMem{0x110000: region}, screenSize)
	if err != nil {
		t.Fatalf("findFramePointer returned error: %v", err)
	}
	if want := int64(0x114010); got != want {
		t.Fatalf("findFramePointer = 0x%x, want 0x%x", got, want)
	}
}

func TestFindFramePointerFallbackWhenNonOpaque(t *testing.T) {
	const screenSize = 64 * 1024

	mapsText := strings.Join([]string{
		"100000-110000 rw-s 00000000 00:06 215 /dev/dri/card0",
		"110000-122000 rw-p 00000000 00:00 0 ",
	}, "\n")

	mappings, err := parseProcMaps(strings.NewReader(mapsText))
	if err != nil {
		t.Fatalf("parseProcMaps failed: %v", err)
	}

	region := make([]byte, 0x12000)
	writeChunkHeader(region, 0x00000, 0x12002)
	fillBGRA(region, 0x00010, screenSize, 0xFF, 0xFF, 0xFF, 0x00)

	got, err := findFramePointer(mappings, sparseMem{0x110000: region}, screenSize)
	if err != nil {
		t.Fatalf("findFramePointer returned error: %v", err)
	}
	if want := int64(0x110010); got != want {
		t.Fatalf("findFramePointer = 0x%x, want 0x%x", got, want)
	}
}

func TestFindFramePointerFallbackNonDRIAdjacentRegion(t *testing.T) {
	const screenSize = 64 * 1024

	mapsText := strings.Join([]string{
		"100000-110000 rw-s 00000000 00:06 215 /dev/dri/card0",
		"110000-114000 r--p 00000000 b3:02 1568 /usr/lib/locale/locale-archive",
		"300000-314000 rw-p 00000000 00:00 0 ",
	}, "\n")

	mappings, err := parseProcMaps(strings.NewReader(mapsText))
	if err != nil {
		t.Fatalf("parseProcMaps failed: %v", err)
	}

	region := make([]byte, 0x14000)
	writeChunkHeader(region, 0x00000, 0x13ff2)
	fillBGRA(region, 0x00010, screenSize, 0xFF, 0xFF, 0xFF, 0xFF)

	got, err := findFramePointer(mappings, sparseMem{0x300000: region}, screenSize)
	if err != nil {
		t.Fatalf("findFramePointer returned error: %v", err)
	}
	if want := int64(0x300010); got != want {
		t.Fatalf("findFramePointer = 0x%x, want 0x%x", got, want)
	}
}
