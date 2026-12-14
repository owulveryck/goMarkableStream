//go:build rm1 && !arm64

package eventhttphandler

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/owulveryck/goMarkableStream/internal/events"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
)

// rm1PressureThreshold separates hovering from writing on the reMarkable 1
// Wacom digitizer, which reports pressures up to about 1000 while the pen only
// hovers.
const rm1PressureThreshold int32 = 1000

// NewRM1EventHandler creates the pen event handler for the reMarkable 1
func NewRM1EventHandler(inputEvents *pubsub.PubSub) *RM1EventHandler {
	return &RM1EventHandler{
		inputEventBus: inputEvents,
	}
}

// RM1EventHandler is an http.Handler that serves the reMarkable 1 pen events
// over SSE.
//
// It differs from EventHandler in two ways: it forwards every pen event, not
// only EvAbs, because the client needs the EvKey proximity events
// (BTN_TOOL_PEN) to know when the pen leaves the screen; and it uses the
// reMarkable 1 hover pressure threshold.
type RM1EventHandler struct {
	inputEventBus *pubsub.PubSub
}

// ServeHTTP implements http.Handler
func (h *RM1EventHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	penSource := events.Pen
	eventC := h.inputEventBus.SubscribeWithFilter("eventListener", pubsub.EventFilter{
		Source: &penSource,
	})
	defer h.inputEventBus.Unsubscribe(eventC)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, _ := w.(http.Flusher)

	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)

	var currentPressure int32

	for {
		select {
		case <-r.Context().Done():
			return
		case event := <-eventC:
			// ABS_PRESSURE
			if event.Type == events.EvAbs && event.Code == 24 {
				currentPressure = event.Value
			}

			// While the pen writes, the frame stream shows the result and the
			// pointer position is redundant.
			if currentPressure > rm1PressureThreshold {
				continue
			}

			buf.Reset()
			if err := encoder.Encode(event); err != nil {
				http.Error(w, "cannot json encode the message "+err.Error(), http.StatusInternalServerError)
				return
			}
			jsonBytes := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))

			w.Write([]byte("data: "))
			w.Write(jsonBytes)
			w.Write([]byte("\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
