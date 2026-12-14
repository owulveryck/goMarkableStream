//go:build linux && !arm64 && rm1

package remarkable

import (
	"fmt"
	"os"
	"strings"
)

// initConfigForFirmware has nothing to detect on the reMarkable 1: the
// framebuffer format does not depend on the firmware version, so the Config
// derived from the constants in const_rm1.go is already right.
func initConfigForFirmware() {}

// isRM1Machine reports whether a board name belongs to a reMarkable 1
// ("reMarkable 1.0", or "reMarkable Prototype 1" on early units).
func isRM1Machine(name string) bool {
	return strings.Contains(name, "reMarkable 1") || strings.Contains(name, "Prototype 1")
}

// checkRM1Machine returns an error when the board is positively identified as
// something other than a reMarkable 1. This binary reads /dev/fb0 with the
// reMarkable 1 geometry and would show garbage anywhere else. When the board
// cannot be identified at all, it gives the benefit of the doubt.
//
// files name the board; the first one that can be read decides.
func checkRM1Machine(files []string) error {
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name := strings.TrimSpace(strings.TrimRight(string(data), "\x00"))
		if isRM1Machine(name) {
			return nil
		}
		return fmt.Errorf("this binary is built for the reMarkable 1 (rm1 build tag) but the device reports %q: use the build for your device", name)
	}
	return nil
}
