//go:build !rm1 || arm64

package main

import (
	"io"

	"github.com/owulveryck/goMarkableStream/internal/eventhttphandler"
	"github.com/owulveryck/goMarkableStream/internal/pubsub"
	"github.com/owulveryck/goMarkableStream/internal/stream"
)

// The handlers that depend on the device. handlers_rm1.go provides the
// reMarkable 1 ones when built with the rm1 tag.

func newStreamHandler(file io.ReaderAt, pointerAddr int64, inputEvents *pubsub.PubSub, deltaThreshold float64) *stream.StreamHandler {
	return stream.NewStreamHandler(file, pointerAddr, inputEvents, deltaThreshold)
}

func newPenEventHandler(inputEvents *pubsub.PubSub) *eventhttphandler.EventHandler {
	return eventhttphandler.NewEventHandler(inputEvents)
}

func newScreenshotHandler(file io.ReaderAt, pointerAddr int64) *stream.ScreenshotHandler {
	return stream.NewScreenshotHandler(file, pointerAddr)
}
