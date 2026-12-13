//go:build rm1 && !arm64

package stream

import (
	"context"
	"image/color"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/owulveryck/goMarkableStream/internal/delta"
	"github.com/owulveryck/goMarkableStream/internal/events"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
	"github.com/owulveryck/goMarkableStream/internal/remarkable"
)

// screenReaderAt is a framebuffer whose content a test can change.
type screenReaderAt struct {
	mu   sync.Mutex
	data []byte
}

func newScreenReaderAt() *screenReaderAt {
	data := make([]byte, remarkable.Config.SizeBytes)
	for i := range data {
		data[i] = 0xFF // white page
	}
	return &screenReaderAt{data: data}
}

func (s *screenReaderAt) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copy(p, s.data[off:]), nil
}

// drawRow blackens one full row of pixels.
func (s *screenReaderAt) drawRow(row int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rowBytes := remarkable.Config.Width * remarkable.Config.BytesPerPixel
	clear(s.data[row*rowBytes : (row+1)*rowBytes])
}

// frameRecorder splits what the handler writes into frames and reports the
// type and total wire size of each.
type frame struct {
	kind byte
	size int
}

type frameRecorder struct {
	hdr     http.Header
	pending []byte
	frames  chan frame
}

func newFrameRecorder() *frameRecorder {
	return &frameRecorder{hdr: http.Header{}, frames: make(chan frame, 1024)}
}

func (f *frameRecorder) Header() http.Header { return f.hdr }
func (f *frameRecorder) WriteHeader(int)     {}
func (f *frameRecorder) Flush()              {}
func (f *frameRecorder) Write(p []byte) (int, error) {
	f.pending = append(f.pending, p...)
	for len(f.pending) >= 4 {
		payload := int(f.pending[1]) | int(f.pending[2])<<8 | int(f.pending[3])<<16
		if len(f.pending) < 4+payload {
			break
		}
		f.frames <- frame{kind: f.pending[0], size: 4 + payload}
		f.pending = f.pending[4+payload:]
	}
	return len(p), nil
}

// next returns the next frame carrying a change, skipping empty deltas.
func (f *frameRecorder) next(t *testing.T, timeout time.Duration) frame {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case fr := <-f.frames:
			if fr.size > emptyDeltaSize {
				return fr
			}
		case <-deadline:
			t.Fatalf("no frame carrying a change within %s", timeout)
		}
	}
}

// quiet reports whether only empty deltas (or nothing) arrive for d.
func (f *frameRecorder) quiet(d time.Duration) bool {
	deadline := time.After(d)
	for {
		select {
		case fr := <-f.frames:
			if fr.size > emptyDeltaSize {
				return false
			}
		case <-deadline:
			return true
		}
	}
}

// startRM1Stream runs the handler with short timings and returns once it has
// stopped, restoring the timings, when the test ends.
func startRM1Stream(t *testing.T, screen *screenReaderAt, bus *pubsub.PubSub) *frameRecorder {
	t.Helper()
	oldTimeout, oldPoll, oldCooldown := rm1InputTimeout, rm1IdlePollInterval, rm1PenLiftCooldown
	rm1InputTimeout, rm1IdlePollInterval, rm1PenLiftCooldown = 60*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond

	h := NewRM1StreamHandler(screen, 0, bus, 0.30)
	rec := newFrameRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/stream?rate=20", nil).WithContext(ctx)

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rec, req)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		rm1InputTimeout, rm1IdlePollInterval, rm1PenLiftCooldown = oldTimeout, oldPoll, oldCooldown
	})
	return rec
}

func TestRM1Stream_FirstFrameIsFull(t *testing.T) {
	rec := startRM1Stream(t, newScreenReaderAt(), pubsub.NewPubSub())

	first := rec.next(t, 2*time.Second)
	if first.kind != delta.FrameTypeFullZstd {
		t.Errorf("first frame type = 0x%02x, want a full frame (0x%02x)", first.kind, delta.FrameTypeFullZstd)
	}
}

// The reMarkable 1 page-turn buttons produce no pen or touch event. A screen
// change must still reach the client when the stream has gone idle.
func TestRM1Stream_ChangeWithoutInputIsSent(t *testing.T) {
	screen := newScreenReaderAt()
	rec := startRM1Stream(t, screen, pubsub.NewPubSub())
	rec.next(t, 2*time.Second) // initial full frame

	// Let the input timeout pass so the stream is idle, and check it is quiet.
	if !rec.quiet(4 * rm1InputTimeout) {
		t.Fatal("frames carrying changes were sent for an unchanged screen")
	}

	screen.drawRow(100)

	changed := rec.next(t, 2*time.Second)
	if changed.kind == delta.FrameTypeFullZstd {
		t.Errorf("one changed row was sent as a full frame (%d bytes)", changed.size)
	}
}

func TestRM1Stream_PenStrokeIsSent(t *testing.T) {
	screen := newScreenReaderAt()
	bus := pubsub.NewPubSub()
	rec := startRM1Stream(t, screen, bus)
	rec.next(t, 2*time.Second)

	// Hovering (pressure under the reMarkable 1 threshold but well above the
	// reMarkable 2 one) then pressing.
	for _, pressure := range []int32{500, 2000} {
		bus.Publish(events.InputEventFromSource{
			Source:     events.Pen,
			InputEvent: events.InputEvent{Type: events.EvAbs, Code: 24, Value: pressure},
		})
	}
	screen.drawRow(200)

	rec.next(t, 2*time.Second)
}

func TestRGB565ToRGBA(t *testing.T) {
	cases := []struct {
		name   string
		lo, hi byte
		want   color.RGBA
	}{
		{"black", 0x00, 0x00, color.RGBA{0, 0, 0, 255}},
		{"white", 0xFF, 0xFF, color.RGBA{255, 255, 255, 255}},
		{"red", 0x00, 0xF8, color.RGBA{255, 0, 0, 255}},
		{"green", 0xE0, 0x07, color.RGBA{0, 255, 0, 255}},
		{"blue", 0x1F, 0x00, color.RGBA{0, 0, 255, 255}},
		{"mid grey", 0x10, 0x84, color.RGBA{132, 130, 132, 255}},
	}
	src := make([]byte, 0, 2*len(cases))
	for _, c := range cases {
		src = append(src, c.lo, c.hi)
	}
	img := rgb565ToRGBA(src, len(cases), 1)
	for i, c := range cases {
		if got := img.RGBAAt(i, 0); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
