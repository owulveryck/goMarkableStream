package delta

import (
	"bytes"
	"testing"
)

// TestRoundTrip_RGB565Frame pins a property the reMarkable 1 stream relies on:
// the encoder does not interpret pixels, so a 16-bit RGB565 frame travels
// through it unchanged as long as its byte length is a multiple of four. Each
// 4-byte unit then holds two pixels. If the encoder ever starts looking inside
// a pixel, this is the test that says the reMarkable 1 needs its own path.
func TestRoundTrip_RGB565Frame(t *testing.T) {
	const width, height, bpp = 1404, 1872, 2
	const frameSize = width * height * bpp
	if frameSize%bytesPerPixel != 0 {
		t.Fatalf("reMarkable 1 frame size %d is not a multiple of %d", frameSize, bytesPerPixel)
	}

	enc := NewEncoder(DefaultThreshold)
	dec := newDecodeStream(t, frameSize)
	frame := newPageFrame(frameSize)

	var buf bytes.Buffer
	step := func(name string) {
		t.Helper()
		buf.Reset()
		if _, err := enc.EncodeWithSize(frame, &buf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		dec.feed(buf.Bytes())
		if !bytes.Equal(dec.frame, frame) {
			t.Fatalf("%s: decoded frame differs from source", name)
		}
	}
	setPixel := func(index int, lo, hi byte) {
		frame[index*bpp], frame[index*bpp+1] = lo, hi
	}

	step("first frame")

	// One pixel in the second half of a 4-byte unit, then one in the first.
	setPixel(500*width+701, 0x00, 0x00)
	step("odd pixel")
	setPixel(500*width+900, 0x12, 0x34)
	step("even pixel")

	setPixel(width*height-1, 0x56, 0x78)
	step("last pixel of the frame")

	for i := range 600 {
		for d := range 3 {
			setPixel((300+i)*width+200+i+d, 0x00, 0x00)
		}
	}
	step("diagonal stroke")

	for i := range frame {
		frame[i] = byte(i * 7)
	}
	step("page turn")

	step("unchanged")
}
