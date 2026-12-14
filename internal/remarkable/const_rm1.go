//go:build rm1 && !arm64

package remarkable

// reMarkable 1 constants. Selected by the rm1 build tag, which produces a
// binary for the reMarkable 1 only; without the tag this file is not compiled
// and the reMarkable 2 constants in const.go apply.
const (
	// Model defines the current device model being used
	Model = Remarkable1

	// ScreenWidth is the visible width of the reMarkable 1 screen in pixels.
	// /dev/fb0 stores RM1StrideWidth pixels per row; the reader drops the rest.
	ScreenWidth = 1404
	// ScreenHeight of the reMarkable 1
	ScreenHeight = 1872

	// RM1StrideWidth is the number of pixels /dev/fb0 stores per row: the
	// visible ones followed by alignment padding.
	RM1StrideWidth = 1408
	// RM1BytesPerPixel is the size of one RGB565 pixel.
	RM1BytesPerPixel = 2

	// ScreenSizeBytes is the size of one visible frame (padding removed) in bytes
	ScreenSizeBytes = ScreenWidth * ScreenHeight * RM1BytesPerPixel

	// MaxXValue represents the maximum X coordinate value from the Wacom digitizer (ABS_X)
	MaxXValue = 15725
	// MaxYValue represents the maximum Y coordinate value from the Wacom digitizer (ABS_Y)
	MaxYValue = 20966

	// PenInputDevice is the Wacom digitizer
	PenInputDevice = "/dev/input/event0"
	// TouchInputDevice is the capacitive touch screen
	TouchInputDevice = "/dev/input/event2"
)
