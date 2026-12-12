//go:build linux && !arm64

package remarkable

func init() {
	// Detect firmware version and update runtime config
	initConfigForFirmware()
}
