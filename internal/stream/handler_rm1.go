//go:build rm1 && !arm64

package stream

import (
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/owulveryck/goMarkableStream/internal/debug"
	"github.com/owulveryck/goMarkableStream/internal/events"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
)

var (
	// rm1PressureThreshold separates hovering from writing on the reMarkable 1
	// Wacom digitizer, which reports pressures up to about 1000 while the pen
	// only hovers.
	rm1PressureThreshold int32 = 1000
	// rm1PenLiftCooldown is how long streaming continues after the pen lifts,
	// to catch the refreshes xochitl still has queued.
	rm1PenLiftCooldown = 500 * time.Millisecond
	// rm1IdlePollInterval is how often the screen is checked while nothing
	// touches it. The reMarkable 1 has physical page-turn buttons that produce
	// no pen or touch event, so without this a page turned with a button would
	// never reach the browser.
	rm1IdlePollInterval = time.Second
	// rm1InputTimeout is how long after the last pen or touch event the
	// stream goes back to idle polling.
	rm1InputTimeout = 2 * time.Second
	// rm1WakeDelay is how soon the first frame is captured after input resumes.
	rm1WakeDelay = 10 * time.Millisecond
)

// emptyDeltaSize is the wire size of a delta frame carrying no change: its
// 4-byte header alone.
const emptyDeltaSize = 4

// RM1StreamHandler is the /stream handler for the reMarkable 1.
//
// The wire format is the one every device uses. A reMarkable 1 frame is 16-bit
// RGB565, and its byte length is a multiple of four, so the delta encoder
// carries it unchanged as 4-byte units, each holding two pixels. The client
// converts to RGBA after decoding.
//
// What differs from StreamHandler is the pacing, for a single-core device:
// frames are read synchronously (a background reader would only compete with
// the encoder for the one core and hold three more frame buffers), and the
// screen keeps being checked once a second while idle.
type RM1StreamHandler struct {
	*StreamHandler
}

// NewRM1StreamHandler creates the reMarkable 1 stream handler reading from file @pointerAddr
func NewRM1StreamHandler(file io.ReaderAt, pointerAddr int64, inputEvents *pubsub.PubSub, deltaThreshold float64) *RM1StreamHandler {
	return &RM1StreamHandler{
		StreamHandler: NewStreamHandler(file, pointerAddr, inputEvents, deltaThreshold),
	}
}

// ServeHTTP implements http.Handler
func (h *RM1StreamHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	debug.Log("Stream: new connection from %s", r.RemoteAddr)

	rate := defaultRate
	if rateStr := r.URL.Query().Get("rate"); rateStr != "" {
		rateInt, err := strconv.Atoi(rateStr)
		if err != nil {
			http.Error(w, "Invalid 'rate' parameter", http.StatusBadRequest)
			return
		}
		rate = time.Duration(rateInt)
	}
	if rate < 1 {
		http.Error(w, "rate value is too low", http.StatusBadRequest)
		return
	}
	activeRate := rate * time.Millisecond

	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.WriteHeader(http.StatusOK)
		return
	}

	if !h.session.TryLock() {
		debug.Log("Stream: rejecting %s, another connection owns the encoder", r.RemoteAddr)
		http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
		return
	}
	defer h.session.Unlock()

	// Force a full frame for the new client
	h.deltaEncoder.Reset()

	absType := uint16(events.EvAbs)
	eventC := h.inputEventsBus.SubscribeWithFilter("stream", pubsub.EventFilter{
		Type: &absType,
	})
	defer h.inputEventsBus.Unsubscribe(eventC)

	rawDataPtr, ok := rawFrameBuffer.Get().(*[]uint8)
	if !ok || rawDataPtr == nil {
		http.Error(w, "Internal error: buffer pool returned invalid value", http.StatusInternalServerError)
		return
	}
	defer rawFrameBuffer.Put(rawDataPtr)
	rawData := *rawDataPtr

	ticker := time.NewTicker(activeRate)
	defer ticker.Stop()

	writing := true
	stopWriting := time.NewTicker(rm1InputTimeout)
	defer stopWriting.Stop()

	cooldownTimer := time.NewTimer(0)
	if !cooldownTimer.Stop() {
		<-cooldownTimer.C
	}
	defer cooldownTimer.Stop()
	cooldownActive := false

	var currentPressure int32

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Connection", "close")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Transfer-Encoding", "chunked")

	// Send the first frame now rather than one tick from now.
	if frameSize := h.fetchAndSendDelta(w, rawData); frameSize > 0 {
		ticker.Reset(adaptRate(frameSize, activeRate))
	}

	for {
		select {
		case <-r.Context().Done():
			debug.Log("Stream: client disconnected (%s)", r.RemoteAddr)
			return
		case event := <-eventC:
			// ABS_PRESSURE
			if event.Code == 24 {
				currentPressure = event.Value
			}

			penDown := event.Source == events.Pen && currentPressure > rm1PressureThreshold
			if event.Source == events.Touch || penDown {
				if !writing {
					debug.Log("Stream: writing resumed (source=%v, pressure=%d)", event.Source, currentPressure)
					ticker.Reset(rm1WakeDelay)
				}
				writing = true
				stopWriting.Reset(rm1InputTimeout)
				if cooldownActive {
					cooldownTimer.Stop()
					cooldownActive = false
				}
			} else if writing && event.Source == events.Pen && !cooldownActive {
				debug.Log("Stream: pen lifted, starting cooldown (pressure=%d)", currentPressure)
				cooldownTimer.Reset(rm1PenLiftCooldown)
				cooldownActive = true
			}
		case <-stopWriting.C:
			if writing {
				debug.Log("Stream: writing paused (no input for %s)", rm1InputTimeout)
				ticker.Reset(rm1IdlePollInterval)
			}
			writing = false
			cooldownActive = false
		case <-cooldownTimer.C:
			if writing && cooldownActive {
				debug.Log("Stream: writing paused (pen lift cooldown expired)")
				writing = false
				ticker.Reset(rm1IdlePollInterval)
			}
			cooldownActive = false
		case <-ticker.C:
			frameSize := h.fetchAndSendDelta(w, rawData)
			if writing {
				next := activeRate
				if frameSize > 0 {
					next = adaptRate(frameSize, activeRate)
				}
				ticker.Reset(next)
			} else if frameSize > emptyDeltaSize {
				// The screen changed with no pen or touch input: a page-turn
				// button. Stream at the active rate until it settles.
				debug.Log("Stream: screen changed while idle (%d bytes), resuming", frameSize)
				writing = true
				stopWriting.Reset(rm1InputTimeout)
				ticker.Reset(adaptRate(frameSize, activeRate))
			}
		}
	}
}
