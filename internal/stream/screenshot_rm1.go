//go:build rm1 && !arm64

package stream

import (
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/owulveryck/goMarkableStream/internal/remarkable"
)

// NewRM1ScreenshotHandler creates a screenshot handler for the reMarkable 1 reading from file @pointerAddr
func NewRM1ScreenshotHandler(file io.ReaderAt, pointerAddr int64) *RM1ScreenshotHandler {
	return &RM1ScreenshotHandler{
		file:        file,
		pointerAddr: pointerAddr,
	}
}

// RM1ScreenshotHandler is an http.Handler that serves PNG screenshots of the
// reMarkable 1 framebuffer, which is RGB565 rather than BGRA.
type RM1ScreenshotHandler struct {
	file        io.ReaderAt
	pointerAddr int64
}

// ServeHTTP implements http.Handler
func (h *RM1ScreenshotHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	imageDataPtr := rawFrameBuffer.Get().(*[]uint8)
	imageData := *imageDataPtr
	defer rawFrameBuffer.Put(imageDataPtr)

	_, err := h.file.ReadAt(imageData, h.pointerAddr)
	if err != nil {
		log.Printf("failed to read framebuffer: %v", err)
		http.Error(w, "failed to read framebuffer", http.StatusInternalServerError)
		return
	}

	img := rgb565ToRGBA(imageData, remarkable.Config.Width, remarkable.Config.Height)

	filename := "remarkable_" + time.Now().Format("20060102_150405") + ".png"

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "no-cache")

	if err := png.Encode(w, img); err != nil {
		log.Printf("failed to encode PNG: %v", err)
	}
}

// rgb565ToRGBA converts a little-endian RGB565 frame to an opaque RGBA image,
// replicating the high bits of each channel into the low ones so that full
// intensity maps to 255.
func rgb565ToRGBA(src []byte, width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i, n := 0, width*height; i < n; i++ {
		px := uint16(src[2*i]) | uint16(src[2*i+1])<<8
		r5 := uint8(px >> 11)
		g6 := uint8(px>>5) & 0x3F
		b5 := uint8(px) & 0x1F
		img.Pix[4*i+0] = r5<<3 | r5>>2
		img.Pix[4*i+1] = g6<<2 | g6>>4
		img.Pix[4*i+2] = b5<<3 | b5>>2
		img.Pix[4*i+3] = 255
	}
	return img
}
