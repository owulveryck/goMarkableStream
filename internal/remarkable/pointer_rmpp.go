package remarkable

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/owulveryck/goMarkableStream/internal/debug"
)

const (
	glibcFlagPrevInUse    = uint64(0x1)
	glibcFlagIsMmapped    = uint64(0x2)
	glibcFlagNonMainArena = uint64(0x4)
	glibcSizeMask         = ^uint64(0x7)
	glibcChunkHeaderSize  = int64(16)
	pageSize              = int64(4096)

	// Allow modest height/stride padding (e.g. 1632x2160x4 = 14,100,480 bytes vs
	// 1632x2154x4 = 14,061,312 bytes) while rejecting unrelated huge arenas.
	maxFramebufferChunkSlack = int64(2 * 1024 * 1024)
)

type memoryMapping struct {
	start int64
	end   int64
	perms string
	path  string
}

func (m memoryMapping) size() int64 {
	return m.end - m.start
}

func (m memoryMapping) isAnonymousRW() bool {
	return m.perms == "rw-p" && m.path == ""
}

func parseProcMaps(r io.Reader) ([]memoryMapping, error) {
	var mappings []memoryMapping
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		startEnd := strings.Split(fields[0], "-")
		if len(startEnd) != 2 {
			continue
		}
		start, err := strconv.ParseInt(startEnd[0], 16, 64)
		if err != nil {
			continue
		}
		end, err := strconv.ParseInt(startEnd[1], 16, 64)
		if err != nil {
			continue
		}
		var path string
		if len(fields) >= 6 {
			path = strings.Join(fields[5:], " ")
		}
		mappings = append(mappings, memoryMapping{
			start: start,
			end:   end,
			perms: fields[1],
			path:  path,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return mappings, nil
}

// candidateRegions orders anonymous rw-p regions large enough to hold screenSize:
// first those immediately following a /dev/dri/card0 mapping (in reverse order
// to preserve legacy preference), then any remaining anonymous rw-p regions.
func candidateRegions(mappings []memoryMapping, screenSize int64) []memoryMapping {
	var afterDRI []memoryMapping
	seen := make(map[int64]bool)

	for i := len(mappings) - 1; i >= 1; i-- {
		cur := mappings[i]
		prev := mappings[i-1]
		if strings.Contains(prev.path, "/dev/dri/card0") &&
			cur.start == prev.end &&
			cur.isAnonymousRW() &&
			cur.size() >= screenSize {
			afterDRI = append(afterDRI, cur)
			seen[cur.start] = true
		}
	}

	var fallback []memoryMapping
	for i := len(mappings) - 1; i >= 0; i-- {
		cur := mappings[i]
		if !seen[cur.start] && cur.isAnonymousRW() && cur.size() >= screenSize {
			fallback = append(fallback, cur)
		}
	}

	return append(afterDRI, fallback...)
}

func findFramePointer(mappings []memoryMapping, mem io.ReaderAt, screenSize int64) (int64, error) {
	candidates := candidateRegions(mappings, screenSize)
	if len(candidates) == 0 {
		return 0, fmt.Errorf("no suitable anonymous rw-p memory regions found")
	}

	var fallbackAddr int64
	for _, region := range candidates {
		addr, validated := scanRegionForFramebuffer(mem, region, screenSize)
		if addr == 0 {
			continue
		}
		if validated {
			debug.Log("RMPP framebuffer located at 0x%x (region 0x%x-0x%x)", addr, region.start, region.end)
			return addr, nil
		}
		if fallbackAddr == 0 {
			fallbackAddr = addr
		}
	}

	if fallbackAddr != 0 {
		debug.Log("RMPP framebuffer fallback located at 0x%x (alpha check did not match)", fallbackAddr)
		return fallbackAddr, nil
	}

	return 0, fmt.Errorf("no framebuffer chunk of at least %d bytes found", screenSize)
}

// scanRegionForFramebuffer walks page-aligned glibc IS_MMAPPED chunks within
// region and returns the payload address (chunk start + 16) of a matching chunk.
// validated is true when the sampled pixels match opaque BGRA (alpha == 0xFF).
func scanRegionForFramebuffer(mem io.ReaderAt, region memoryMapping, screenSize int64) (int64, bool) {
	maxChunkSize := screenSize + maxFramebufferChunkSlack
	var header [8]byte
	var unvalidatedAddr int64

	for addr := region.start; addr+glibcChunkHeaderSize <= region.end; {
		if _, err := mem.ReadAt(header[:], addr+8); err != nil {
			break
		}
		rawHdr := binary.LittleEndian.Uint64(header[:])
		if (rawHdr&glibcFlagIsMmapped) == 0 || (rawHdr&(glibcFlagPrevInUse|glibcFlagNonMainArena)) != 0 {
			break
		}

		chunkSize := int64(rawHdr & glibcSizeMask)
		if chunkSize < pageSize || addr+chunkSize > region.end {
			break
		}

		// glibc mmap chunks may have mchunk_size slightly below the page-aligned
		// allocation size (e.g. 0x35cff2 inside a 0x35d000 mmap). Advance to
		// the next page boundary so multi-chunk regions are walked cleanly.
		step := (chunkSize + pageSize - 1) &^ (pageSize - 1)
		if step <= 0 || addr+step > region.end {
			break
		}

		if chunkSize >= screenSize && chunkSize <= maxChunkSize && addr+glibcChunkHeaderSize+screenSize <= region.end {
			payloadAddr := addr + glibcChunkHeaderSize
			if looksLikeBGRAFramebuffer(mem, payloadAddr, screenSize) {
				return payloadAddr, true
			}
			if unvalidatedAddr == 0 {
				unvalidatedAddr = payloadAddr
			}
		}

		addr += step
	}

	return unvalidatedAddr, false
}

// looksLikeBGRAFramebuffer checks that sampled pixels across the candidate
// buffer have an opaque BGRA alpha channel (byte[3] == 0xFF), distinguishing
// Qt's RGB32/ARGB32 framebuffer from e-ink waveform buffers of similar size.
func looksLikeBGRAFramebuffer(mem io.ReaderAt, payloadAddr, screenSize int64) bool {
	const numSamples = 64
	numPixels := screenSize / 4
	if numPixels < numSamples {
		return false
	}

	var px [4]byte
	opaque := 0
	for i := int64(0); i < numSamples; i++ {
		off := ((i * numPixels) / numSamples) * 4
		if _, err := mem.ReadAt(px[:], payloadAddr+off); err != nil {
			return false
		}
		if px[3] == 0xFF {
			opaque++
		}
	}

	return opaque*10 >= numSamples*9
}
