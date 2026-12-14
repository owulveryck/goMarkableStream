//go:build rm1 && !arm64

package main

import (
	"io"

	"github.com/owulveryck/goMarkableStream/internal/eventhttphandler"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
	"github.com/owulveryck/goMarkableStream/internal/stream"
)

// The reMarkable 1 versions of the handlers that depend on the device.

func newStreamHandler(file io.ReaderAt, pointerAddr int64, inputEvents *pubsub.PubSub, deltaThreshold float64) *stream.RM1StreamHandler {
	return stream.NewRM1StreamHandler(file, pointerAddr, inputEvents, deltaThreshold)
}

func newPenEventHandler(inputEvents *pubsub.PubSub) *eventhttphandler.RM1EventHandler {
	return eventhttphandler.NewRM1EventHandler(inputEvents)
}

func newScreenshotHandler(file io.ReaderAt, pointerAddr int64) *stream.RM1ScreenshotHandler {
	return stream.NewRM1ScreenshotHandler(file, pointerAddr)
}
