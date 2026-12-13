//go:build rm1 && !arm64

package eventhttphandler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/owulveryck/goMarkableStream/internal/events"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
)

// lockedRecorder is a ResponseWriter that can be read while the handler writes.
type lockedRecorder struct {
	mu   sync.Mutex
	hdr  http.Header
	body strings.Builder
}

func (l *lockedRecorder) Header() http.Header { return l.hdr }
func (l *lockedRecorder) WriteHeader(int)     {}
func (l *lockedRecorder) Flush()              {}
func (l *lockedRecorder) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.body.Write(p)
}
func (l *lockedRecorder) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.body.String()
}

func penEvent(typ, code uint16, value int32) events.InputEventFromSource {
	return events.InputEventFromSource{
		Source:     events.Pen,
		InputEvent: events.InputEvent{Type: typ, Code: code, Value: value},
	}
}

func TestRM1EventHandler(t *testing.T) {
	bus := pubsub.NewPubSub()
	h := NewRM1EventHandler(bus)

	ctx, cancel := context.WithCancel(context.Background())
	rec := &lockedRecorder{hdr: http.Header{}}
	req := httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rec, req)
	}()
	defer func() {
		cancel()
		<-done
	}()

	// send publishes until the handler has subscribed and the marker shows up.
	waitFor := func(what string, publish func(), marker string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			publish()
			time.Sleep(5 * time.Millisecond)
			if strings.Contains(rec.String(), marker) {
				return
			}
		}
		t.Fatalf("%s: %q never appeared in:\n%s", what, marker, rec.String())
	}

	// Proximity is an EvKey event: the reMarkable 2 handler filters those out.
	waitFor("proximity event", func() { bus.Publish(penEvent(events.EvKey, 320, 1)) }, `"Code":320`)

	// Pressure 500 is hovering on a reMarkable 1 (it would be "writing" with
	// the reMarkable 2 threshold of 100): positions keep flowing.
	bus.Publish(penEvent(events.EvAbs, 24, 500))
	waitFor("hover position", func() { bus.Publish(penEvent(events.EvAbs, 1, 5000)) }, `"Value":5000`)

	// Writing: positions stop.
	bus.Publish(penEvent(events.EvAbs, 24, 2000))
	time.Sleep(20 * time.Millisecond)
	bus.Publish(penEvent(events.EvAbs, 1, 7777))
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(rec.String(), `"Value":7777`) {
		t.Error("position forwarded while the pen is writing")
	}

	// Lifting the pen resumes them.
	bus.Publish(penEvent(events.EvAbs, 24, 0))
	waitFor("position after lift", func() { bus.Publish(penEvent(events.EvAbs, 1, 8888)) }, `"Value":8888`)
}
