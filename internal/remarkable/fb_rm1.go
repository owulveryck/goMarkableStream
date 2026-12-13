//go:build linux && arm && rm1

package remarkable

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// machineFiles are where the kernel names the board.
var machineFiles = []string{"/proc/device-tree/model", "/sys/devices/soc0/machine"}

// GetFileAndPointer maps the reMarkable 1 framebuffer.
//
// Unlike the reMarkable 2 and the Paper Pro, whose pixels have to be read out
// of xochitl's memory, the reMarkable 1 exposes them directly through
// /dev/fb0. The device is mapped read-only and wrapped in a reader that hides
// the row padding. The returned offset is always 0.
func GetFileAndPointer() (io.ReaderAt, int64, error) {
	if err := checkRM1Machine(machineFiles); err != nil {
		return nil, 0, err
	}

	file, err := os.OpenFile("/dev/fb0", os.O_RDONLY, 0)
	if err != nil {
		return nil, 0, err
	}
	fb, err := syscall.Mmap(int(file.Fd()), 0, RM1FramebufferBytes, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		file.Close()
		return nil, 0, fmt.Errorf("cannot map /dev/fb0: %w", err)
	}

	reader, err := newRM1FramebufferReader(fb, func() error {
		return errors.Join(syscall.Munmap(fb), file.Close())
	})
	if err != nil {
		_ = syscall.Munmap(fb)
		file.Close()
		return nil, 0, err
	}
	return reader, 0, nil
}
