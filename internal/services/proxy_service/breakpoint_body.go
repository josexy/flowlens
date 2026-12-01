package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	bodyspool "github.com/josexy/flowlens/internal/pkg/body_spool"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
)

var breakpointBodySlots = make(chan struct{}, 4)

const breakpointBodyTimeout = 10 * time.Second

// stitchedBody replays a consumed prefix before the remaining network stream.
// Closing the reader closes every owned handle before deleting its spool.
type stitchedBody struct {
	io.Reader
	prefix, original io.ReadCloser
	store            *bodyspool.Store
	once             sync.Once
	err              error
}

func (b *stitchedBody) Close() error {
	b.once.Do(func() { b.err = errors.Join(b.prefix.Close(), b.original.Close(), b.store.Close()) })
	return b.err
}

// breakpointBodyOwner stays private to one phase. The broker leases only its
// buffered payload. Pause/Release drain those leases before forwarding/Close.
type breakpointBodyOwner struct {
	forward  io.ReadCloser
	decoded  bodyspool.Payload
	buffered bool
	info     breakpointservice.BodyInfo
}

func (b *breakpointBodyOwner) Open(ctx context.Context) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !b.buffered {
		return nil, errors.New("breakpoint body is not buffered")
	}
	return b.decoded.Open()
}
func (b *breakpointBodyOwner) Close() error {
	if b.forward == nil {
		return nil
	}
	err := b.forward.Close()
	b.forward = nil
	return err
}
func (b *breakpointBodyOwner) take() io.ReadCloser { body := b.forward; b.forward = nil; return body }

func breakpointEncoding(fields []HTTPHeaderField) string {
	var values []string
	for _, f := range fields {
		if strings.EqualFold(f.Name, "Content-Encoding") {
			values = append(values, f.Value)
		}
	}
	return strings.Join(values, ",")
}
func breakpointStreaming(contentType string) bool {
	value := strings.ToLower(contentType)
	return strings.Contains(value, "text/event-stream") || strings.Contains(value, "ndjson") || strings.Contains(value, "json-seq")
}

// prepareBreakpointBody reads no more than limit+1 encoded bytes. Its deadline
// includes slot waiting, and its interruption callback is joined before any
// store cleanup or body handoff. The callback never closes a spool store.
func prepareBreakpointBody(ctx context.Context, req *http.Request, body io.ReadCloser, length int64, fields []HTTPHeaderField, request bool) (owner *breakpointBodyOwner, skip bool, err error) {
	if body == nil {
		body = http.NoBody
	}
	owner = &breakpointBodyOwner{forward: body, info: breakpointservice.BodyInfo{Availability: "available", Size: length, ContentType: firstHeaderFieldValue(fields, "Content-Type"), ContentEncoding: breakpointEncoding(fields)}}
	if body == http.NoBody {
		owner.buffered, owner.info.Size = true, 0
		owner.info.Editable = validateRewriteTextType(owner.info.ContentType) == nil
		return owner, false, nil
	}
	if length > breakpointservice.MaxBodyBytes {
		owner.info.Availability, owner.info.Reason = "too_large", "body exceeds 8 MiB"
		owner.info.Truncated = true
		return owner, request, nil
	}
	if !request && breakpointStreaming(owner.info.ContentType) {
		owner.info.Availability, owner.info.Reason = "streaming", "streaming response body"
		return owner, false, nil
	}
	readCtx, cancel := context.WithTimeout(ctx, breakpointBodyTimeout)
	defer cancel()
	select {
	case breakpointBodySlots <- struct{}{}:
		defer func() { <-breakpointBodySlots }()
	case <-readCtx.Done():
		return owner, false, readCtx.Err()
	}
	store, err := bodyspool.New("flowlens-breakpoint-body-")
	if err != nil {
		return owner, false, err
	}
	handoff := false
	defer func() {
		if !handoff {
			_ = store.Close()
		}
	}()
	callbackDone := make(chan struct{})
	stop := context.AfterFunc(readCtx, func() {
		defer close(callbackDone)
		if request {
			_ = mitmproxy.AbortHTTPRequestRead(req, readCtx.Err())
		}
		_ = body.Close()
	})
	var joinOnce sync.Once
	join := func() {
		joinOnce.Do(func() {
			if !stop() {
				<-callbackDone
			}
		})
	}
	// This defer runs before store.Close and after every payload reader closes.
	defer join()
	raw, err := store.Read(readCtx, io.LimitReader(body, breakpointservice.MaxBodyBytes+1), bodyspool.DefaultInlineLimit)
	if err != nil {
		return owner, false, err
	}
	join()
	if err := readCtx.Err(); err != nil {
		return owner, false, err
	}
	if raw.Size() > breakpointservice.MaxBodyBytes {
		prefix, err := raw.Open()
		if err != nil {
			return owner, false, err
		}
		owner.forward = &stitchedBody{Reader: io.MultiReader(prefix, body), prefix: prefix, original: body, store: store}
		owner.info.Availability, owner.info.Reason, owner.info.Truncated = "too_large", "body exceeds 8 MiB", true
		handoff = true
		return owner, request, nil
	}
	if err := body.Close(); err != nil {
		return owner, false, err
	}
	forward, err := raw.Open()
	if err != nil {
		return owner, false, err
	}
	owner.forward = &rewriteSpoolBody{ReadCloser: forward, store: store}
	handoff = true
	owner.buffered, owner.decoded, owner.info.Size = true, raw, raw.Size()
	if hasUnsupportedContentEncoding(owner.info.ContentEncoding) {
		owner.info.Reason = "unsupported content encoding"
		return owner, false, nil
	}
	encoded, err := raw.Open()
	if err != nil {
		return owner, false, err
	}
	defer encoded.Close()
	decoded, decodeErr := getDecodedReader(encoded, owner.info.ContentEncoding)
	if decodeErr != nil {
		owner.info.Reason = decodeErr.Error()
		return owner, false, nil
	}
	defer decoded.Close()
	payload, decodeErr := store.Read(readCtx, io.LimitReader(decoded, breakpointservice.MaxBodyBytes+1), bodyspool.DefaultInlineLimit)
	if decodeErr != nil {
		owner.info.Reason = decodeErr.Error()
		return owner, false, readCtx.Err()
	}
	if payload.Size() > breakpointservice.MaxBodyBytes {
		owner.info.Availability, owner.info.Reason = "too_large", "decoded body exceeds 8 MiB"
		return owner, false, nil
	}
	owner.decoded = payload
	data, err := rewritePayloadBytes(payload)
	if err != nil {
		return owner, false, err
	}
	if err := validateRewriteTextType(owner.info.ContentType); err != nil {
		owner.info.Reason = err.Error()
		return owner, false, nil
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		owner.info.Reason = "body is binary or not valid UTF-8"
		return owner, false, nil
	}
	owner.info.Editable = true
	return owner, false, readCtx.Err()
}

type breakpointEncodedBuffer struct {
	bytes.Buffer
	ctx context.Context
}

func (b *breakpointEncodedBuffer) Write(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	if b.Len()+len(p) > breakpointservice.MaxBodyBytes {
		return 0, errors.New("encoded body exceeds 8 MiB")
	}
	return b.Buffer.Write(p)
}

// Encode synchronously so no encoder goroutine can outlive validation or own a
// spool after shutdown. Each emitted write is bounded and cancellation-aware.
func prepareBreakpointText(ctx context.Context, text, encoding string) (io.ReadCloser, int64, error) {
	if len(text) > breakpointservice.MaxBodyBytes {
		return nil, 0, errors.New("body exceeds 8 MiB")
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, 0, errors.New("body must be UTF-8 text without NUL bytes")
	}
	if hasUnsupportedContentEncoding(encoding) {
		return nil, 0, errors.New("unsupported content encoding")
	}
	buffer := &breakpointEncodedBuffer{ctx: ctx}
	var writer io.Writer = buffer
	var closers []io.Closer
	for _, token := range slices.Backward(normalizedContentEncodingTokens(encoding)) {
		next, err := newBodyEncoderWriter(writer, token)
		if err != nil {
			_ = closeBodyEncoderWriters(closers)
			return nil, 0, err
		}
		writer = next
		closers = append(closers, next)
	}
	_, err := io.Copy(writer, strings.NewReader(text))
	err = errors.Join(err, closeBodyEncoderWriters(closers), ctx.Err())
	if err != nil {
		return nil, 0, err
	}
	store, err := bodyspool.New("flowlens-breakpoint-edited-")
	if err != nil {
		return nil, 0, err
	}
	payload, err := store.Read(ctx, bytes.NewReader(buffer.Bytes()), bodyspool.DefaultInlineLimit)
	if err != nil {
		_ = store.Close()
		return nil, 0, err
	}
	reader, err := payload.Open()
	if err != nil {
		_ = store.Close()
		return nil, 0, err
	}
	return &rewriteSpoolBody{ReadCloser: reader, store: store}, payload.Size(), nil
}
