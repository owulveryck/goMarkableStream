//go:build rm1 && !arm64

package remarkable

import (
	"bytes"
	"io"
	"sync"
	"testing"
)

// paddedFrame builds a framebuffer as /dev/fb0 stores it: every visible byte
// is a function of its position in the packed frame, every padding byte is
// 0xEE, a value the visible area never holds.
func paddedFrame() (fb, visible []byte) {
	fb = make([]byte, RM1FramebufferBytes)
	visible = make([]byte, ScreenSizeBytes)
	for row := 0; row < ScreenHeight; row++ {
		for col := 0; col < rm1StrideRowBytes; col++ {
			if col < rm1VisibleRowBytes {
				i := row*rm1VisibleRowBytes + col
				v := byte(i % 199)
				visible[i] = v
				fb[row*rm1StrideRowBytes+col] = v
			} else {
				fb[row*rm1StrideRowBytes+col] = 0xEE
			}
		}
	}
	return fb, visible
}

func TestRM1Config(t *testing.T) {
	if Model != Remarkable1 {
		t.Fatalf("Model = %v, want Remarkable1", Model)
	}
	if Config.Width != 1404 || Config.Height != 1872 || Config.BytesPerPixel != 2 {
		t.Errorf("Config = %dx%d, %d bytes/pixel; want 1404x1872, 2", Config.Width, Config.Height, Config.BytesPerPixel)
	}
	if Config.SizeBytes != 1404*1872*2 {
		t.Errorf("Config.SizeBytes = %d, want %d", Config.SizeBytes, 1404*1872*2)
	}
	// The stream carries the frame through the 4-byte delta encoder.
	if Config.SizeBytes%4 != 0 {
		t.Errorf("frame size %d is not a multiple of 4", Config.SizeBytes)
	}
}

func TestRM1ReaderDropsRowPadding(t *testing.T) {
	fb, visible := paddedFrame()
	r, err := newRM1FramebufferReader(fb, nil)
	if err != nil {
		t.Fatal(err)
	}

	got := make([]byte, ScreenSizeBytes)
	n, err := r.ReadAt(got, 0)
	if err != nil || n != ScreenSizeBytes {
		t.Fatalf("ReadAt = %d, %v; want %d, nil", n, err, ScreenSizeBytes)
	}
	if !bytes.Equal(got, visible) {
		t.Fatal("frame read through the reader differs from the visible pixels")
	}
}

func TestRM1ReaderOffsets(t *testing.T) {
	fb, visible := paddedFrame()
	r, err := newRM1FramebufferReader(fb, nil)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		off, len int
	}{
		{"inside a row", 10, 100},
		{"across a row boundary", rm1VisibleRowBytes - 7, 50},
		{"several rows from mid-row", 3*rm1VisibleRowBytes + 5, 4 * rm1VisibleRowBytes},
		{"last bytes", ScreenSizeBytes - 9, 9},
	}
	for _, c := range cases {
		got := make([]byte, c.len)
		n, err := r.ReadAt(got, int64(c.off))
		if err != nil || n != c.len {
			t.Errorf("%s: ReadAt = %d, %v; want %d, nil", c.name, n, err, c.len)
			continue
		}
		if !bytes.Equal(got, visible[c.off:c.off+c.len]) {
			t.Errorf("%s: wrong bytes", c.name)
		}
	}

	// Reading past the end returns what there is, and io.EOF.
	got := make([]byte, 20)
	n, err := r.ReadAt(got, ScreenSizeBytes-5)
	if n != 5 || err != io.EOF {
		t.Errorf("read past the end = %d, %v; want 5, io.EOF", n, err)
	}
	if _, err := r.ReadAt(got, -1); err == nil {
		t.Error("negative offset accepted")
	}
}

func TestRM1ReaderRejectsShortFramebuffer(t *testing.T) {
	if _, err := newRM1FramebufferReader(make([]byte, RM1FramebufferBytes-1), nil); err == nil {
		t.Error("framebuffer one byte short accepted")
	}
}

// Close must wait for reads in progress and make later reads fail cleanly:
// on the device the buffer is a mapping, and touching it after it is unmapped
// is a segfault. Run with -race.
func TestRM1ReaderCloseDuringReads(t *testing.T) {
	fb, _ := paddedFrame()
	released := 0
	var r *RM1FramebufferReader
	r, err := newRM1FramebufferReader(fb, func() error {
		released++
		// Stands in for munmap: any read still running would now see this.
		clear(fb)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, ScreenSizeBytes)
			<-start
			for {
				n, err := r.ReadAt(buf, 0)
				if err != nil {
					return
				}
				// A read that succeeded must have seen the frame whole, never
				// one that release() was clearing underneath it.
				if n != ScreenSizeBytes || buf[n-1] != byte((n-1)%199) || buf[1] != 1 {
					t.Error("ReadAt returned a frame torn by Close")
					return
				}
			}
		}()
	}
	close(start)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	if err := r.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if released != 1 {
		t.Errorf("release called %d times, want 1", released)
	}
	if _, err := r.ReadAt(make([]byte, 16), 0); err == nil {
		t.Error("ReadAt after Close succeeded")
	}
}
