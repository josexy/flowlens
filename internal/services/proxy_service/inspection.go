package proxyservice

import (
	"context"
	"errors"
	"io"
	"unicode/utf8"
)

// Cap each disk read so a canceled selection need not finish an entire file.
type interruptibleReader struct {
	ctx context.Context
	r   io.Reader
}

func (r interruptibleReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p[:min(len(p), 64<<10)])
}

const messagePreviewBytes = 256

func messagePreview(data []byte) string {
	if len(data) <= messagePreviewBytes {
		return string(data)
	}
	end := messagePreviewBytes
	for end > 0 && !utf8.RuneStart(data[end]) {
		end--
	}
	return string(data[:end]) + "…"
}

// WebSocketPayload reads the original bytes of a deferred inspection message.
type WebSocketPayload struct {
	Read func(context.Context) (string, error)
}

func (s *ProxyService) previewMessage(id, generation uint64, index int, msg *WebSocketMessage) *WebSocketMessage {
	if msg == nil || msg.spooled == nil {
		return msg
	}
	preview := *msg
	preview.Data = msg.spooled.preview
	preview.spooled = nil
	preview.Payload = &WebSocketPayload{Read: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		s.captureLifecycleMu.RLock()
		defer s.captureLifecycleMu.RUnlock()
		if generation != s.captureGeneration {
			return "", errSpillEntryNotFound
		}
		// The source can move to an HBIN segment between preview and open.
		if s.trafficEntries.Contains(id) {
			src := io.NewSectionReader(msg.spooled.file, msg.spooled.offset, int64(msg.DataSize))
			data := make([]byte, msg.DataSize)
			_, err := io.ReadFull(interruptibleReader{ctx, src}, data)
			if err == nil {
				return bytes2String(data), nil
			}
			if s.trafficEntries.Contains(id) {
				return "", err
			}
		}
		return s.captureSpillStore().message(ctx, id, index)
	}}
	return &preview
}

func (s *captureSpillStore) message(ctx context.Context, id uint64, index int) (string, error) {
	r, err := s.BodyReader(id)
	if err != nil {
		return "", err
	}
	return DecodeWebSocketPayload(ctx, r, hbinVersionCurrent, index)
}

// DecodeTrafficPreview reads both HTTP bodies and defers large WebSocket
// payloads. The caller can release r on return, so load must reopen the
// source and read the message at the supplied zero-based index.
func DecodeTrafficPreview(ctx context.Context, r io.Reader, version uint16, load func(context.Context, int) (string, error)) (*TrafficBodyView, error) {
	return decodeTrafficBody(r, version, &messageSelection{ctx: ctx, index: -1, load: load})
}

// DecodeWebSocketPayload returns the original bytes at a zero-based message
// index. It decompresses the shared HBIN record only through that message.
func DecodeWebSocketPayload(ctx context.Context, r io.Reader, version uint16, index int) (string, error) {
	if index < 0 {
		return "", errors.New("invalid WebSocket message index")
	}
	view, err := decodeTrafficBody(r, version, &messageSelection{ctx: ctx, index: index})
	if err != nil {
		return "", err
	}
	if len(view.WebSocketMessages) == 0 {
		return "", errors.New("WebSocket message not found")
	}
	return view.WebSocketMessages[0].Data, nil
}

type messageSelection struct {
	ctx   context.Context
	index int
	load  func(context.Context, int) (string, error)
}
