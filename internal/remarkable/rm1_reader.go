//go:build rm1 && !arm64

package remarkable

import (
	"errors"
	"io"
	"sync"

	"github.com/owulveryck/goMarkableStream/internal/trace"
)

const (
	rm1VisibleRowBytes = ScreenWidth * RM1BytesPerPixel
	rm1StrideRowBytes  = RM1StrideWidth * RM1BytesPerPixel

	// RM1FramebufferBytes is the size of the framebuffer as /dev/fb0 stores
	// it, padding included.
	RM1FramebufferBytes = rm1StrideRowBytes * ScreenHeight
)

// RM1FramebufferReader serves the visible part of the reMarkable 1 framebuffer.
//
// /dev/fb0 stores RM1StrideWidth pixels per row but only the first ScreenWidth
// are on screen. ReadAt presents the frame as if the padding did not exist:
// offsets and lengths are in bytes of the packed ScreenWidth x ScreenHeight
// frame, so the rest of the program never sees the extra columns.
type RM1FramebufferReader struct {
	// mu keeps Close from unmapping the framebuffer under a ReadAt that is
	// still copying from it, which would be a segfault rather than an error.
	mu      sync.RWMutex
	fb      []byte       // padded framebuffer; nil once closed
	release func() error // unmaps fb and closes the device
}

// newRM1FramebufferReader wraps a padded framebuffer. release, if not nil, is
// called once by Close after the last reader has left.
func newRM1FramebufferReader(fb []byte, release func() error) (*RM1FramebufferReader, error) {
	if len(fb) < RM1FramebufferBytes {
		return nil, errors.New("remarkable: framebuffer smaller than one reMarkable 1 frame")
	}
	return &RM1FramebufferReader{fb: fb, release: release}, nil
}

// ReadAt implements io.ReaderAt over the packed visible frame.
func (r *RM1FramebufferReader) ReadAt(p []byte, off int64) (n int, err error) {
	span := trace.BeginSpan("frame_capture")
	defer func() {
		trace.EndSpan(span, map[string]any{
			"bytes_read": n,
			"error":      err != nil,
		})
	}()

	if off < 0 {
		return 0, errors.New("remarkable: negative offset")
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.fb == nil {
		return 0, errors.New("remarkable: framebuffer reader is closed")
	}

	for n < len(p) {
		if off >= ScreenSizeBytes {
			return n, io.EOF
		}
		row := int(off / rm1VisibleRowBytes)
		col := int(off % rm1VisibleRowBytes)
		start := row * rm1StrideRowBytes
		c := copy(p[n:], r.fb[start+col:start+rm1VisibleRowBytes])
		n += c
		off += int64(c)
	}
	return n, nil
}

// Close releases the framebuffer once no ReadAt is in progress.
// Safe to call multiple times.
func (r *RM1FramebufferReader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.fb == nil {
		return nil
	}
	r.fb = nil
	if r.release == nil {
		return nil
	}
	return r.release()
}
