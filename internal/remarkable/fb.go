//go:build !linux || (!arm && !arm64)

package remarkable

import (
	"errors"
	"io"
	"io/fs"
	"os"
)

// dummyFramebufferPath is an optional raw framebuffer dump used when running
// outside of a reMarkable. It is not shipped with the repository; when it is
// absent, a blank frame is served instead.
const dummyFramebufferPath = "./testdata/full_memory_region.raw"

// GetFileAndPointer finds the filedescriptor of the xochitl process and the pointer address of the virtual framebuffer
func GetFileAndPointer() (io.ReaderAt, int64, error) {
	return &dummyPicture{}, 0, nil

}

type dummyPicture struct{}

func (dummypicture *dummyPicture) ReadAt(p []byte, off int64) (n int, err error) {
	f, err := os.Open(dummyFramebufferPath)
	if errors.Is(err, fs.ErrNotExist) {
		clear(p)
		return len(p), nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.ReadAt(p, off)
}
