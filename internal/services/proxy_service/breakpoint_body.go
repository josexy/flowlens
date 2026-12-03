package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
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

// breakpointBodyTimeout bounds the wait for a pre-read slot and, separately,
// the pre-read itself. Either expiry degrades the breakpoint the way an
// oversized body does; it never drops the exchange. Tests shorten it.
var breakpointBodyTimeout = 10 * time.Second

const breakpointBodyTimedOut = "timed_out"

// breakpointPreread lets the pre-read stop at its deadline without closing the
// network body. While the deadline is set, each read runs in a goroutine; a
// read still in flight at expiry keeps its bytes for the next Read, so the
// forwarding reader loses nothing. At most one read is in flight at a time.
type breakpointPreread struct {
	body     io.ReadCloser
	ctx      context.Context // the exchange: its cancellation is an error
	deadline context.Context // nil once handed off for forwarding
	expired  bool
	buf      []byte
	inflight chan breakpointReadResult
	pending  []byte
	err      error
}

type breakpointReadResult struct {
	n   int
	err error
}

func (r *breakpointPreread) Read(p []byte) (int, error) {
	if len(r.pending) > 0 {
		n := copy(p, r.pending)
		r.pending = r.pending[n:]
		return n, nil
	}
	if r.err != nil {
		return 0, r.err
	}
	if r.inflight == nil {
		if r.deadline == nil {
			return r.body.Read(p)
		}
		if r.expired {
			return 0, io.EOF
		}
		if len(p) == 0 {
			return 0, nil
		}
		if r.buf == nil {
			r.buf = make([]byte, 32*1024)
		}
		body, buf, done := r.body, r.buf[:min(len(p), len(r.buf))], make(chan breakpointReadResult, 1)
		r.inflight = done
		go func() {
			n, err := body.Read(buf)
			done <- breakpointReadResult{n, err}
		}()
	}
	var result breakpointReadResult
	if r.deadline == nil {
		result = <-r.inflight
	} else {
		select {
		case result = <-r.inflight:
		case <-r.deadline.Done():
			if err := r.ctx.Err(); err != nil {
				return 0, err
			}
			// End the spool read here; the in-flight read belongs to forwarding.
			r.expired = true
			return 0, io.EOF
		}
	}
	r.inflight = nil
	n := copy(p, r.buf[:result.n])
	r.pending, r.err = r.buf[n:result.n], result.err
	if n == 0 {
		return 0, r.err
	}
	return n, nil
}

// Close may run while a read is in flight; the network body unblocks it.
func (r *breakpointPreread) Close() error { return r.body.Close() }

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
	// decodedOK reports that decoded holds the payload decoded within limits.
	decodedOK bool
	info      breakpointservice.BodyInfo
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

func validateBreakpointTextType(contentType string) error {
	err := validateRewriteTextType(contentType)
	if err == nil {
		return nil
	}
	switch err.Error() {
	case "continuous streaming bodies cannot be rewritten":
		return errors.New(breakpointservice.BodyReasonStreamingType)
	case "binary bodies cannot be rewritten":
		return errors.New(breakpointservice.BodyReasonBinaryContentType)
	}
	return err
}

func (b *breakpointBodyOwner) markTimedOut() {
	b.info.Availability, b.info.Reason, b.info.Truncated = breakpointBodyTimedOut, breakpointservice.BodyReasonTimedOut, true
}

// prepareBreakpointBody reads no more than limit+1 encoded bytes. Waiting for a
// slot and reading each have their own deadline; on expiry the read prefix is
// stitched back and requests skip while responses pause headers-only. Only
// cancellation of ctx interrupts the network read, through a callback joined
// before any store cleanup or body handoff. It never closes a spool store.
func prepareBreakpointBody(ctx context.Context, req *http.Request, body io.ReadCloser, length int64, fields []HTTPHeaderField, request bool) (owner *breakpointBodyOwner, skip bool, err error) {
	if body == nil {
		body = http.NoBody
	}
	owner = &breakpointBodyOwner{forward: body, info: breakpointservice.BodyInfo{Availability: "available", Size: length, ContentType: firstHeaderFieldValue(fields, "Content-Type"), ContentEncoding: breakpointEncoding(fields)}}
	if body == http.NoBody {
		owner.buffered, owner.info.Size = true, 0
		owner.info.Editable = validateBreakpointTextType(owner.info.ContentType) == nil
		return owner, false, nil
	}
	if length > breakpointservice.MaxBodyBytes {
		owner.info.Availability, owner.info.Reason = "too_large", breakpointservice.BodyReasonTooLarge
		owner.info.Truncated = true
		return owner, request, nil
	}
	if !request && breakpointStreaming(owner.info.ContentType) {
		owner.info.Availability, owner.info.Reason = "streaming", breakpointservice.BodyReasonStreaming
		return owner, false, nil
	}
	slotCtx, cancelSlot := context.WithTimeout(ctx, breakpointBodyTimeout)
	select {
	case breakpointBodySlots <- struct{}{}:
		cancelSlot()
		defer func() { <-breakpointBodySlots }()
	case <-slotCtx.Done():
		cancelSlot()
		if err := ctx.Err(); err != nil {
			return owner, false, err
		}
		owner.markTimedOut()
		return owner, request, nil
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
	readCtx, cancel := context.WithTimeout(ctx, breakpointBodyTimeout)
	defer cancel()
	preread := &breakpointPreread{body: body, ctx: ctx, deadline: readCtx}
	callbackDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(callbackDone)
		if request {
			_ = mitmproxy.AbortHTTPRequestRead(req, ctx.Err())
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
	raw, err := store.Read(ctx, io.LimitReader(preread, breakpointservice.MaxBodyBytes+1), bodyspool.DefaultInlineLimit)
	if err != nil {
		return owner, false, err
	}
	join()
	if err := ctx.Err(); err != nil {
		return owner, false, err
	}
	if raw.Size() > breakpointservice.MaxBodyBytes || preread.expired {
		prefix, err := raw.Open()
		if err != nil {
			return owner, false, err
		}
		// Forwarding waits for the network without the pre-read deadline.
		preread.deadline = nil
		owner.forward = &stitchedBody{Reader: io.MultiReader(prefix, preread), prefix: prefix, original: preread, store: store}
		if raw.Size() > breakpointservice.MaxBodyBytes {
			owner.info.Availability, owner.info.Reason, owner.info.Truncated = "too_large", breakpointservice.BodyReasonTooLarge, true
		} else {
			owner.markTimedOut()
		}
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
		owner.info.Reason = breakpointservice.BodyReasonUnsupportedEncoding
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
		return owner, false, ctx.Err()
	}
	if payload.Size() > breakpointservice.MaxBodyBytes {
		owner.info.Availability, owner.info.Reason = "too_large", breakpointservice.BodyReasonDecodedTooLarge
		return owner, false, nil
	}
	owner.decoded, owner.decodedOK = payload, true
	data, err := rewritePayloadBytes(payload)
	if err != nil {
		return owner, false, err
	}
	if err := validateBreakpointTextType(owner.info.ContentType); err != nil {
		owner.info.Reason = err.Error()
		return owner, false, nil
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		owner.info.Reason = breakpointservice.BodyReasonBinaryOrInvalidUTF8
		return owner, false, nil
	}
	owner.info.Editable = true
	return owner, false, ctx.Err()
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

// prepareBody prepares a replacement body, or re-encodes the decoded original
// when replacement is nil. A non-nil result owns a new spool.
func (m effectiveHTTPMessage) prepareBody(ctx context.Context, replacement *breakpointservice.BodyReplacement, fields []HTTPHeaderField, encoding string) (io.ReadCloser, int64, error) {
	if replacement == nil {
		if !m.body.decodedOK {
			return nil, 0, errors.New("cannot change the Content-Encoding of a body that was not decoded: " + m.body.info.Reason)
		}
		reader, err := m.body.decoded.Open()
		if err != nil {
			return nil, 0, err
		}
		defer reader.Close()
		return prepareBreakpointReplacement(ctx, reader, encoding)
	}
	switch replacement.Kind {
	case breakpointservice.BodyNone:
		return http.NoBody, 0, nil
	case breakpointservice.BodyText:
		text := replacement.Text
		if contentType := firstHeaderFieldValue(fields, "Content-Type"); validateBreakpointTextType(contentType) != nil {
			return nil, 0, fmt.Errorf("a Text body cannot use Content-Type %q", contentType)
		}
		if len(text) > breakpointservice.MaxBodyBytes {
			return nil, 0, errors.New("body exceeds 8 MiB")
		}
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return nil, 0, errors.New("body must be UTF-8 text without NUL bytes")
		}
		return prepareBreakpointReplacement(ctx, strings.NewReader(text), encoding)
	case breakpointservice.BodyFile:
		return prepareBreakpointFile(ctx, replacement.FilePath, encoding)
	}
	return nil, 0, fmt.Errorf("unknown body type %q", replacement.Kind)
}

// prepareBreakpointFile reads one regular file. Checking the path before
// opening it keeps a FIFO or device from blocking validation, and the open
// handle must still be that file. The file is closed before returning.
func prepareBreakpointFile(ctx context.Context, path, encoding string) (io.ReadCloser, int64, error) {
	if path == "" {
		return nil, 0, errors.New("choose a file for the body")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, fmt.Errorf("cannot read the body file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("the body file must be a regular file")
	}
	if info.Size() > breakpointservice.MaxBodyBytes {
		return nil, 0, errors.New("body file exceeds 8 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("cannot read the body file: %w", err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("cannot read the body file: %w", err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, 0, errors.New("the body file changed while it was opened")
	}
	return prepareBreakpointReplacement(ctx, file, encoding)
}

// prepareBreakpointReplacement encodes at most 8 MiB of decoded content into a
// new spool, and the encoded result is bounded the same way. Encode
// synchronously so no encoder goroutine can outlive validation or own a spool
// after shutdown. Each emitted write is bounded and cancellation-aware.
func prepareBreakpointReplacement(ctx context.Context, src io.Reader, encoding string) (io.ReadCloser, int64, error) {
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
	// Hide any ReadFrom so every write goes through the bounded buffer.
	n, err := io.Copy(struct{ io.Writer }{writer}, io.LimitReader(src, breakpointservice.MaxBodyBytes+1))
	if err == nil && n > breakpointservice.MaxBodyBytes {
		err = errors.New("body exceeds 8 MiB")
	}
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
