package proxyservice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/josexy/flowlens/internal/pkg/compresspool"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

const (
	hbinMagic                         = "PGHI"
	hbinVersionOldestSupported uint16 = 1
	hbinVersionCurrent         uint16 = 3
	hbinMaxHeaderFields               = 1 << 20
)

// History file layout
//
// All numeric fields are big-endian. Variable strings and byte slices use the
// shared helpers below:
//   - string: u32 byte length + UTF-8 bytes
//   - bytes:  u32 byte length + raw bytes
//   - optional structs: u8 present flag, followed by fields when present == 1
//
// Index file (.hidx):
//   - u32 entry_count
//   - repeated entry_count times:
//   - u64 traffic_id
//   - u32 header_offset, absolute byte offset in the matching .hbin file
//   - u32 body_offset, absolute byte offset in the matching .hbin file
//
// Binary file (.hbin):
//   - 4 bytes magic: "PGHI"
//   - u16 version
//   - string history_key
//   - string history_alias
//   - i64 created_at_unix_nano
//   - u32 entry_count
//   - repeated traffic entries. Each entry has two independently addressable
//     sections, and .hidx stores the offsets to both:
//   - entry header at header_offset:
//     hbinWriteEntryHeader fields: traffic metadata, request/response header fields,
//     optional request/response metrics, and optional traffic error. Bodies are
//     not stored in this section. Version 1 stores HTTP message metrics and
//     certificate validity as Unix microsecond timestamps.
//     HeaderSize stores the logical display head size, including the start
//     line and final CRLF. Earlier development values are not converted.
//     The current layout appends an optional process block to metadata after
//     Certificate. For entries whose type is "tcp", the traffic error is
//     followed by an optional raw TCP tunnel block:
//   - u8 raw_tcp_present
//   - when raw_tcp_present == 1: string source, string host_port, u8 tls
//   - version 2 appends u8 connection_timings_present, followed by six i64
//     Unix microsecond timestamps (DNS, connect, TLS start/end) when present.
//     Version 1 remains readable and has no connection timing block.
//   - version 3 keeps the version 2 layout; only the meaning of binary
//     WebSocket payload bytes changes (see below).
//   - entry body at body_offset:
//   - u32 compressed_body_size
//   - zstd stream of hbinWriteEntryBody fields:
//   - u8 request_body_flag, 0 = text display, 1 = binary display,
//     2 = captured body unavailable
//   - bytes request_body_raw_bytes
//   - u8 response_body_flag, 0 = text display, 1 = binary display,
//     2 = captured body unavailable
//   - bytes response_body_raw_bytes
//   - u32 websocket_message_count
//   - repeated websocket messages: u8 direction, u8 msg_type,
//     bytes payload, i32 data_size, optional traffic error
//   - u8 websocket_messages_truncated
//
// HTTP body bytes are the raw captured bytes in every version. The body flags
// only describe how the UI renders them in TrafficBodyView. Version 3 stores
// binary WebSocket payloads as raw bytes; versions 1 and 2 store them as
// standard Base64 text, which the reader decodes.
func encodeHistoryMetadata(hbinFile io.Writer, md HistoryMetadata) error {
	if _, err := io.WriteString(hbinFile, hbinMagic); err != nil {
		return err
	}
	if err := binary.Write(hbinFile, binary.BigEndian, hbinVersionCurrent); err != nil {
		return err
	}
	if err := hbinWriteString(hbinFile, md.Key); err != nil {
		return err
	}
	if err := hbinWriteString(hbinFile, md.Alias); err != nil {
		return err
	}
	if err := binary.Write(hbinFile, binary.BigEndian, md.CreatedAt); err != nil {
		return err
	}
	return nil
}

func encodeTrafficEntry(hindexFile io.Writer, hbinFile io.WriteSeeker, te *TrafficEntry, bv *trafficBodyViewInner) error {
	return hbinWriteEntry(hindexFile, hbinFile, te, bv)
}

func DecodeHistoryMetadata(r io.Reader) (*HistoryMetadata, error) {
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil {
		return nil, err
	}
	if string(magic) != hbinMagic {
		return nil, fmt.Errorf("hbin: invalid magic %q", magic)
	}
	var version uint16
	if err := binary.Read(r, binary.BigEndian, &version); err != nil {
		return nil, err
	}
	if !isSupportedHistoryFormatVersion(version) {
		return nil, fmt.Errorf("hbin: unsupported version %d", version)
	}
	key, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	alias, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	var createdAt int64
	if err := binary.Read(r, binary.BigEndian, &createdAt); err != nil {
		return nil, err
	}
	var entriesCount uint32
	if err := binary.Read(r, binary.BigEndian, &entriesCount); err != nil {
		return nil, err
	}
	return &HistoryMetadata{
		Key:           key,
		Alias:         alias,
		CreatedAt:     createdAt,
		Total:         int(entriesCount),
		FormatVersion: version,
	}, nil
}

func DecodeTrafficEntry(r io.Reader) (*TrafficEntry, error) {
	return DecodeTrafficEntryWithVersion(r, hbinVersionCurrent)
}

func DecodeTrafficEntryWithVersion(r io.Reader, formatVersion uint16) (*TrafficEntry, error) {
	if !isSupportedHistoryFormatVersion(formatVersion) {
		return nil, fmt.Errorf("hbin: unsupported version %d", formatVersion)
	}
	return hbinReadEntryHeader(r, formatVersion, false)
}

// DecodeTrafficEntrySummaryWithVersion reads the fields needed by history rows,
// skipping other header values, trailers, certificates, and unused TLS details
// without materializing their payloads. The result is not a complete record:
// inspection and actions must use DecodeTrafficEntryWithVersion instead.
func DecodeTrafficEntrySummaryWithVersion(r io.Reader, formatVersion uint16) (*TrafficEntry, error) {
	if !isSupportedHistoryFormatVersion(formatVersion) {
		return nil, fmt.Errorf("hbin: unsupported version %d", formatVersion)
	}
	return hbinReadEntryHeader(r, formatVersion, true)
}

func isSupportedHistoryFormatVersion(version uint16) bool {
	return version >= hbinVersionOldestSupported && version <= hbinVersionCurrent
}

func convertToTrafficBodyView(bvi *trafficBodyViewInner) (*TrafficBodyView, error) {
	return convertBodyView(context.Background(), bvi)
}

func convertBodyView(ctx context.Context, bvi *trafficBodyViewInner) (*TrafficBodyView, error) {
	bv := &TrafficBodyView{
		RequestBodyUnavailable:  bvi.RequestBodyUnavailable,
		ResponseBodyUnavailable: bvi.ResponseBodyUnavailable,
		RequestBodyBinary:       bvi.RequestBodyBinary,
		ResponseBodyBinary:      bvi.ResponseBodyBinary,
		WebSocketMessages:       materializedWebSocketMessages(bvi.WebSocketMessages),
		WsMsgsTruncated:         bvi.WsMsgsTruncated,
	}

	if bvi.RequestBodyReader != nil {
		reqBodyBytes, err := readBodyContext(ctx, bvi.RequestBodyReader, bvi.RequestBodySize)
		if err != nil {
			return nil, fmt.Errorf("failed to read request body: %w", err)
		}
		bv.RequestBody, bv.RequestBodyBinary = encodeTrafficBodyView(reqBodyBytes, bvi.RequestBodyBinary)
	}
	if bvi.ResponseBodyReader != nil {
		rspBodyBytes, err := readBodyContext(ctx, bvi.ResponseBodyReader, bvi.ResponseBodySize)
		if err != nil {
			return nil, fmt.Errorf("failed to read response body: %w", err)
		}
		bv.ResponseBody, bv.ResponseBodyBinary = encodeTrafficBodyView(rspBodyBytes, bvi.ResponseBodyBinary)
	}
	return bv, nil
}

func readBodyContext(ctx context.Context, r io.Reader, size int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctx.Done() != nil {
		r = interruptibleReader{ctx, r}
	}
	return readBodyOfSize(r, size)
}

// readBodyOfSize reads a body whose size is known in advance with a single
// allocation. A wrong size only costs extra growth, never data.
func readBodyOfSize(r io.Reader, size int64) ([]byte, error) {
	if owned, ok := r.(*hbinBodyReader); ok {
		// HBIN decoded these bytes into an exclusively owned allocation.
		// Ordinary capture readers can share capture buffers and must still
		// take the copying path below, so views never alias capture memory.
		data := owned.data[len(owned.data)-owned.Len():]
		owned.Close()
		return data, nil
	}
	if size <= 0 || size >= math.MaxInt {
		return io.ReadAll(r)
	}
	buf := make([]byte, size)
	n, err := io.ReadFull(r, buf)
	switch {
	case err == io.EOF || err == io.ErrUnexpectedEOF:
		return buf[:n], nil
	case err != nil:
		return nil, err
	}
	rest, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return buf, nil
	}
	return append(buf, rest...), nil
}

// encodeTrafficBodyView hands freshly read body bytes to the view without a
// copy, and marks them binary when they are flagged or are not valid UTF-8.
// The caller owns bodyBytes and must not modify them afterwards.
func encodeTrafficBodyView(bodyBytes []byte, flagged bool) (string, bool) {
	return bytes2String(bodyBytes), flagged || !utf8.Valid(bodyBytes)
}

// DecodeTrafficBodyWithVersion reads an HBIN entry body written with
// formatVersion. Binary WebSocket payloads from files older than v3 are
// restored to their original bytes.
func DecodeTrafficBodyWithVersion(r io.Reader, formatVersion uint16) (*TrafficBodyView, error) {
	return decodeTrafficBody(r, formatVersion, nil)
}

func decodeTrafficBody(r io.Reader, formatVersion uint16, selection *messageSelection) (*TrafficBodyView, error) {
	bvi, err := hbinReadBody(r, formatVersion, selection)
	defer func() {
		bvi.closeReqBodyReaderSafely()
		bvi.closeRspBodyReaderSafely()
	}()
	if err != nil {
		return nil, err
	}
	return convertToTrafficBodyView(bvi)
}

// DecodeTrafficRequestBody reads the raw request body of an HBIN entry body
// written with formatVersion, and whether it is marked for binary display.
func DecodeTrafficRequestBody(r io.Reader, formatVersion uint16) ([]byte, bool, error) {
	if !isSupportedHistoryFormatVersion(formatVersion) {
		return nil, false, fmt.Errorf("hbin: unsupported version %d", formatVersion)
	}
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil {
		return nil, false, err
	}
	dec, err := compresspool.AcquireZstdDecoder(io.LimitReader(r, int64(size)))
	if err != nil {
		return nil, false, fmt.Errorf("hbin: zstd decompress: %w", err)
	}
	defer func() {
		compresspool.ReleaseZstdDecoder(dec)
	}()
	var reqEnc uint8
	if err := binary.Read(dec, binary.BigEndian, &reqEnc); err != nil {
		return nil, false, err
	}
	if reqEnc > 2 {
		return nil, false, fmt.Errorf("hbin: invalid request body encoding %d", reqEnc)
	}
	if reqEnc == 2 {
		return nil, false, errors.New("hbin: request body unavailable")
	}
	reqBodyBytes, err := hbinReadBytes(dec)
	if err != nil {
		return nil, false, err
	}
	return reqBodyBytes, reqEnc == 1, nil
}

func hbinWriteEntry(hindexFile io.Writer, hbinFile io.WriteSeeker, te *TrafficEntry, bv *trafficBodyViewInner) error {
	offset, err := hbinFile.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if offset < 0 || offset > int64(^uint32(0)) {
		return fmt.Errorf("hbin: header offset out of range: %d", offset)
	}
	// size|id1|header_index1|body_index1|id2|header_index2|body_index2
	if err := binary.Write(hindexFile, binary.BigEndian, uint64(te.ID)); err != nil {
		return err
	}
	if err := binary.Write(hindexFile, binary.BigEndian, uint32(offset)); err != nil {
		return err
	}
	if err := hbinWriteEntryHeader(hbinFile, te); err != nil {
		return err
	}
	offset, err = hbinFile.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if offset < 0 || offset > int64(^uint32(0)) {
		return fmt.Errorf("hbin: body offset out of range: %d", offset)
	}
	if err := binary.Write(hindexFile, binary.BigEndian, uint32(offset)); err != nil {
		return err
	}
	bodySizeOffset := offset
	if err := binary.Write(hbinFile, binary.BigEndian, uint32(0)); err != nil {
		return err
	}

	compressedBody := &hbinCountingWriter{w: hbinFile}
	encw, err := compresspool.AcquireZstdEncoder(compressedBody)
	if err != nil {
		return err
	}
	defer func() {
		compresspool.ReleaseZstdEncoder(encw)
	}()
	bodyView := bv
	if bodyView == nil {
		bodyView = &trafficBodyViewInner{}
	} else {
		clone := *bodyView
		bodyView = &clone
	}
	bodyView.RequestBodyUnavailable = bodyView.RequestBodyUnavailable || !harCurrentBodyAvailable(
		te.Request,
		bodyView.RequestBodyReader != nil,
	)
	bodyView.ResponseBodyUnavailable = bodyView.ResponseBodyUnavailable || !harCurrentBodyAvailable(
		te.Response,
		bodyView.ResponseBodyReader != nil,
	)
	if te.Type == "tcp" {
		bodyView = &trafficBodyViewInner{}
	}
	if err := hbinWriteEntryBody(encw, bodyView); err != nil {
		return err
	}
	if err := encw.Close(); err != nil {
		return err
	}
	if compressedBody.n > int64(^uint32(0)) {
		return fmt.Errorf("hbin: compressed body too large: %d", compressedBody.n)
	}
	endOffset, err := hbinFile.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := hbinFile.Seek(bodySizeOffset, io.SeekStart); err != nil {
		return err
	}
	if err := binary.Write(hbinFile, binary.BigEndian, uint32(compressedBody.n)); err != nil {
		return err
	}
	_, err = hbinFile.Seek(endOffset, io.SeekStart)
	return err
}

type hbinCountingWriter struct {
	w io.Writer
	n int64
}

func (w *hbinCountingWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	w.n += int64(n)
	return n, err
}

func hbinReadEntryHeader(r io.Reader, formatVersion uint16, summary bool) (*TrafficEntry, error) {
	te := new(TrafficEntry)
	if err := binary.Read(r, binary.BigEndian, &te.ID); err != nil {
		return nil, err
	}
	var err error
	if te.Type, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if te.StartedAt, err = hbinReadTime(r); err != nil {
		return nil, err
	}
	if te.Method, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if te.URL, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if te.Host, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if te.Path, err = hbinReadString(r); err != nil {
		return nil, err
	}
	var statusCode int32
	if err := binary.Read(r, binary.BigEndian, &statusCode); err != nil {
		return nil, err
	}
	te.StatusCode = int(statusCode)
	if te.Status, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if te.Metadata, err = hbinReadEntryMetadata(r, summary, te.Type == "tcp"); err != nil {
		return nil, err
	}
	if te.Request, err = hbinReadOptHTTPMessage(r, summary, nil); err != nil {
		return nil, err
	}
	if summary && IsGRPC(te) {
		te.rpcSummary = new(grpcwire.Code)
	}
	if te.Response, err = hbinReadOptHTTPMessage(r, summary, te.rpcSummary); err != nil {
		return nil, err
	}
	if te.Error, err = hbinReadOptTrafficError(r); err != nil {
		return nil, err
	}
	if te.Type == "tcp" {
		if te.RawTCP, err = hbinReadOptRawTCPTunnelInfo(r); err != nil {
			return nil, err
		}
	}
	if formatVersion >= 2 {
		timings, err := hbinReadConnectionTimings(r)
		if err != nil {
			return nil, err
		}
		if timings != nil {
			if te.Metadata == nil {
				te.Metadata = &Metadata{}
			}
			te.Metadata.ConnectionTimings = timings
		}
	}
	return te, nil
}

func hbinReadEntryMetadata(r io.Reader, summary, tcp bool) (*Metadata, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	md := new(Metadata)
	var err error
	if md.LocalSourceAddr, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if md.LocalDestinationAddr, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if md.RemoteSourceAddr, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if md.RemoteDestinationAddr, err = hbinReadString(r); err != nil {
		return nil, err
	}
	if md.LocalConnectionEstablishedAt, err = hbinReadTime(r); err != nil {
		return nil, err
	}
	if md.RemoteConnectionEstablishedAt, err = hbinReadTime(r); err != nil {
		return nil, err
	}
	if md.RequestProcessedAt, err = hbinReadTime(r); err != nil {
		return nil, err
	}
	if md.SSLHandshakeCompletedAt, err = hbinReadTime(r); err != nil {
		return nil, err
	}
	if md.TLS, err = hbinReadOptTLSState(r, summary, tcp); err != nil {
		return nil, err
	}
	if md.Certificate, err = hbinReadOptServerCertificate(r, !summary); err != nil {
		return nil, err
	}
	if md.Process, err = hbinReadOptProcessInfo(r); err != nil {
		return nil, err
	}
	return md, nil
}

func hbinWriteEntryHeader(w io.Writer, te *TrafficEntry) error {
	if err := binary.Write(w, binary.BigEndian, te.ID); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.Type); err != nil {
		return err
	}
	if err := hbinWriteTime(w, te.StartedAt); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.Method); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.URL); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.Host); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.Path); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, int32(te.StatusCode)); err != nil {
		return err
	}
	if err := hbinWriteString(w, te.Status); err != nil {
		return err
	}
	if err := hbinWriteEntryMetadata(w, te.Metadata); err != nil {
		return err
	}
	if err := hbinWriteOptHTTPMessage(w, te.Request); err != nil {
		return err
	}
	if err := hbinWriteOptHTTPMessage(w, te.Response); err != nil {
		return err
	}
	if err := hbinWriteOptTrafficError(w, te.Error); err != nil {
		return err
	}
	if te.Type == "tcp" {
		if err := hbinWriteOptRawTCPTunnelInfo(w, te.RawTCP); err != nil {
			return err
		}
	}
	var timings *HTTPConnectionTimings
	if te.Metadata != nil {
		timings = te.Metadata.ConnectionTimings
	}
	return hbinWriteConnectionTimings(w, timings)
}

func hbinWriteConnectionTimings(w io.Writer, timings *HTTPConnectionTimings) error {
	if timings == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	return binary.Write(w, binary.BigEndian, timings)
}

func hbinReadConnectionTimings(r io.Reader) (*HTTPConnectionTimings, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	if present != 1 {
		return nil, fmt.Errorf("hbin: invalid connection timings marker %d", present)
	}
	timings := new(HTTPConnectionTimings)
	if err := binary.Read(r, binary.BigEndian, timings); err != nil {
		return nil, err
	}
	return timings, nil
}

func hbinWriteOptRawTCPTunnelInfo(w io.Writer, info *RawTCPTunnelInfo) error {
	if info == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := hbinWriteString(w, string(info.Source)); err != nil {
		return err
	}
	if err := hbinWriteString(w, info.HostPort); err != nil {
		return err
	}
	var tls uint8
	if info.TLS {
		tls = 1
	}
	return binary.Write(w, binary.BigEndian, tls)
}

func hbinReadOptRawTCPTunnelInfo(r io.Reader) (*RawTCPTunnelInfo, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	source, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	hostPort, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	var tls uint8
	if err := binary.Read(r, binary.BigEndian, &tls); err != nil {
		return nil, err
	}
	return &RawTCPTunnelInfo{
		Source:   RawTCPTunnelSource(source),
		HostPort: hostPort,
		TLS:      tls == 1,
	}, nil
}

func hbinWriteEntryMetadata(w io.Writer, md *Metadata) error {
	if md == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	for _, s := range []string{
		md.LocalSourceAddr, md.LocalDestinationAddr,
		md.RemoteSourceAddr, md.RemoteDestinationAddr,
	} {
		if err := hbinWriteString(w, s); err != nil {
			return err
		}
	}
	for _, t := range []time.Time{
		md.LocalConnectionEstablishedAt, md.RemoteConnectionEstablishedAt,
		md.RequestProcessedAt, md.SSLHandshakeCompletedAt,
	} {
		if err := hbinWriteTime(w, t); err != nil {
			return err
		}
	}
	if err := hbinWriteOptTLSState(w, md.TLS); err != nil {
		return err
	}
	if err := hbinWriteOptServerCertificate(w, md.Certificate); err != nil {
		return err
	}
	return hbinWriteOptProcessInfo(w, md.Process)
}

func hbinWriteOptProcessInfo(w io.Writer, process *ProcessInfo) error {
	if process == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := hbinWriteString(w, string(process.Status)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, process.PID); err != nil {
		return err
	}
	for _, value := range []string{
		process.DisplayName,
		process.ProcessName,
		process.ExecutablePath,
		process.AppID,
		process.IconKey,
		process.Source,
		process.IdentityConfidence,
		process.UnavailableReason,
	} {
		if err := hbinWriteString(w, value); err != nil {
			return err
		}
	}
	return nil
}

func hbinReadOptProcessInfo(r io.Reader) (*ProcessInfo, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	status, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	process := &ProcessInfo{Status: ProcessStatus(status)}
	if err := binary.Read(r, binary.BigEndian, &process.PID); err != nil {
		return nil, err
	}
	fields := []*string{
		&process.DisplayName,
		&process.ProcessName,
		&process.ExecutablePath,
		&process.AppID,
		&process.IconKey,
		&process.Source,
		&process.IdentityConfidence,
		&process.UnavailableReason,
	}
	for _, field := range fields {
		*field, err = hbinReadString(r)
		if err != nil {
			return nil, err
		}
	}
	return process, nil
}

func hbinWriteEntryBody(w io.Writer, bv *trafficBodyViewInner) error {
	// encode request body
	reqEnc := uint8(0)
	if bv.RequestBodyUnavailable {
		reqEnc = 2
	} else if bv.RequestBodyBinary {
		reqEnc = 1
	}
	if err := binary.Write(w, binary.BigEndian, reqEnc); err != nil {
		return err
	}
	if err := hbinWriteFromReader(w, bv.RequestBodyReader, bv.RequestBodySize); err != nil {
		return err
	}
	// encode response body
	rspEnc := uint8(0)
	if bv.ResponseBodyUnavailable {
		rspEnc = 2
	} else if bv.ResponseBodyBinary {
		rspEnc = 1
	}
	if err := binary.Write(w, binary.BigEndian, rspEnc); err != nil {
		return err
	}
	if err := hbinWriteFromReader(w, bv.ResponseBodyReader, bv.ResponseBodySize); err != nil {
		return err
	}
	// encode WebSocket messages
	if err := binary.Write(w, binary.BigEndian, uint32(len(bv.WebSocketMessages))); err != nil {
		return err
	}
	for _, msg := range bv.WebSocketMessages {
		if err := hbinWriteWebSocketMessage(w, msg); err != nil {
			return err
		}
	}
	var wsTruncated uint8
	if bv.WsMsgsTruncated {
		wsTruncated = 1
	}
	if err := binary.Write(w, binary.BigEndian, wsTruncated); err != nil {
		return err
	}
	return nil
}

func hbinReadEntryBody(r io.Reader, formatVersion uint16) (bv *trafficBodyViewInner, err error) {
	return hbinReadBody(r, formatVersion, nil)
}

func hbinReadBody(r io.Reader, formatVersion uint16, selection *messageSelection) (bv *trafficBodyViewInner, err error) {
	if selection != nil {
		r = interruptibleReader{selection.ctx, r}
	}
	if !isSupportedHistoryFormatVersion(formatVersion) {
		return nil, fmt.Errorf("hbin: unsupported version %d", formatVersion)
	}
	var size uint32
	if err = binary.Read(r, binary.BigEndian, &size); err != nil {
		err = fmt.Errorf("hbin: read body size: %w", err)
		return
	}
	decoder, err := compresspool.AcquireZstdDecoder(io.LimitReader(r, int64(size)))
	if err != nil {
		return nil, fmt.Errorf("hbin: zstd decompress: %w", err)
	}
	defer compresspool.ReleaseZstdDecoder(decoder)
	var dec io.Reader = decoder
	if selection != nil {
		dec = interruptibleReader{selection.ctx, decoder}
	}
	single := selection != nil && selection.index >= 0
	readSide := hbinReadBytesAsReader
	if single {
		readSide = func(r io.Reader) (io.ReadCloser, int64, error) {
			_, err := hbinReadStringValue(r, false)
			return nil, 0, err
		}
	}
	bv = new(trafficBodyViewInner)
	// decode request body
	var reqEnc uint8
	if err = binary.Read(dec, binary.BigEndian, &reqEnc); err != nil {
		err = fmt.Errorf("hbin: read request encoding: %w", err)
		return
	}
	if reqEnc > 2 {
		err = fmt.Errorf("hbin: invalid request body encoding %d", reqEnc)
		return
	}
	switch reqEnc {
	case 1:
		bv.RequestBodyBinary = true
	case 2:
		bv.RequestBodyUnavailable = true
	}
	reqBodyReader, reqBodySize, err := readSide(dec)
	if err != nil {
		err = fmt.Errorf("hbin: read request body: %w", err)
		return
	}
	if reqBodyReader != nil {
		bv.RequestBodySize = reqBodySize
		bv.RequestBodyReader = reqBodyReader
	}
	// decode response body
	var rspEnc uint8
	if err = binary.Read(dec, binary.BigEndian, &rspEnc); err != nil {
		err = fmt.Errorf("hbin: read response encoding: %w", err)
		return
	}
	if rspEnc > 2 {
		err = fmt.Errorf("hbin: invalid response body encoding %d", rspEnc)
		return
	}
	switch rspEnc {
	case 1:
		bv.ResponseBodyBinary = true
	case 2:
		bv.ResponseBodyUnavailable = true
	}
	rspBodyReader, rspBodySize, err := readSide(dec)
	if err != nil {
		err = fmt.Errorf("hbin: read response body: %w", err)
		return
	}
	if rspBodyReader != nil {
		bv.ResponseBodySize = rspBodySize
		bv.ResponseBodyReader = rspBodyReader
	}
	// decode WebSocket messages
	var wsMsgCount uint32
	if err = binary.Read(dec, binary.BigEndian, &wsMsgCount); err != nil {
		err = fmt.Errorf("hbin: read WebSocket message count: %w", err)
		return
	}
	if wsMsgCount > 0 {
		if !single {
			bv.WebSocketMessages = make([]*WebSocketMessage, 0, min(wsMsgCount, 1024))
		}
		for i := uint32(0); i < wsMsgCount; i++ {
			msg, err := hbinReadWebSocketMessage(dec, formatVersion, selection, int(i))
			if err != nil {
				err = fmt.Errorf("hbin: read WebSocket message #%d: %w", i+1, err)
				return nil, err
			}
			if !single || selection.index == int(i) {
				bv.WebSocketMessages = append(bv.WebSocketMessages, msg)
				if single {
					return bv, nil
				}
			}
		}
	}
	var wsTruncated uint8
	if err = binary.Read(dec, binary.BigEndian, &wsTruncated); err != nil {
		err = fmt.Errorf("hbin: read WebSocket messages truncated flag: %w", err)
		return
	}
	bv.WsMsgsTruncated = wsTruncated == 1
	return
}

func hbinWriteOptHTTPMessage(w io.Writer, msg *HTTPMessage) error {
	if msg == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := hbinWriteString(w, msg.Proto); err != nil {
		return err
	}
	if err := hbinWriteHeaderFields(
		w,
		msg.HeaderFields,
		msg.HeadersTruncated,
		msg.HeaderOrderUnavailable,
	); err != nil {
		return err
	}
	if err := hbinWriteHeaderFields(
		w,
		msg.TrailerFields,
		msg.TrailersTruncated,
		msg.TrailerOrderUnavailable,
	); err != nil {
		return err
	}
	return hbinWriteOptHTTPMessageMetrics(w, msg.Metrics)
}

func hbinReadOptHTTPMessage(r io.Reader, summary bool, status *grpcwire.Code) (*HTTPMessage, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	proto, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	headerMode, trailerMode := hbinHeadersAll, hbinHeadersAll
	if summary {
		headerMode, trailerMode = hbinHeadersContentType, hbinHeadersNone
	}
	var initial, trailers *hbinRPCFields
	if status != nil {
		initial, trailers = new(hbinRPCFields), new(hbinRPCFields)
	}
	headerFields, headersTruncated, headerOrderUnavailable, err := hbinReadHeaderFields(r, headerMode, initial)
	if err != nil {
		return nil, err
	}
	trailerFields, trailersTruncated, trailerOrderUnavailable, err := hbinReadHeaderFields(r, trailerMode, trailers)
	if err != nil {
		return nil, err
	}
	metrics, err := hbinReadOptHTTPMessageMetrics(r)
	if err != nil {
		return nil, err
	}
	msg := &HTTPMessage{
		Proto:                   proto,
		HeaderFields:            headerFields,
		HeadersTruncated:        headersTruncated,
		HeaderOrderUnavailable:  headerOrderUnavailable,
		TrailerFields:           trailerFields,
		TrailersTruncated:       trailersTruncated,
		TrailerOrderUnavailable: trailerOrderUnavailable,
		Metrics:                 metrics,
	}
	if status != nil {
		*status = finalRPCCode(msg, initial.code, trailers.code, trailers.nonempty)
	}
	return msg, nil
}

func hbinWriteOptHTTPMessageMetrics(w io.Writer, metrics *HTTPMessageMetrics) error {
	if metrics == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	for _, value := range []int64{
		metrics.StartedAtMicros,
		metrics.EndedAtMicros,
		metrics.HeaderSize,
		metrics.BodySize,
	} {
		if err := binary.Write(w, binary.BigEndian, value); err != nil {
			return err
		}
	}
	return hbinWriteString(w, string(metrics.State))
}

func hbinReadOptHTTPMessageMetrics(r io.Reader) (*HTTPMessageMetrics, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	metrics := new(HTTPMessageMetrics)
	for _, target := range []*int64{
		&metrics.StartedAtMicros,
		&metrics.EndedAtMicros,
		&metrics.HeaderSize,
		&metrics.BodySize,
	} {
		if err := binary.Read(r, binary.BigEndian, target); err != nil {
			return nil, err
		}
	}
	state, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	metrics.State = HTTPMessageState(state)
	return metrics, nil
}

func hbinWriteHeaderFields(
	w io.Writer,
	fields []HTTPHeaderField,
	truncated bool,
	orderUnavailable bool,
) error {
	present := uint8(0)
	if fields != nil {
		present = 1
	}
	if err := binary.Write(w, binary.BigEndian, present); err != nil {
		return err
	}
	if fields != nil {
		if len(fields) > hbinMaxHeaderFields {
			return fmt.Errorf("hbin: too many header fields: %d", len(fields))
		}
		if err := binary.Write(w, binary.BigEndian, uint32(len(fields))); err != nil {
			return err
		}
		for _, field := range fields {
			if err := hbinWriteString(w, field.Name); err != nil {
				return err
			}
			if err := hbinWriteString(w, field.Value); err != nil {
				return err
			}
		}
	}
	truncatedValue := uint8(0)
	if truncated {
		truncatedValue = 1
	}
	if err := binary.Write(w, binary.BigEndian, truncatedValue); err != nil {
		return err
	}
	orderUnavailableValue := uint8(0)
	if orderUnavailable {
		orderUnavailableValue = 1
	}
	return binary.Write(w, binary.BigEndian, orderUnavailableValue)
}

type hbinHeaderReadMode uint8

const (
	hbinHeadersAll hbinHeaderReadMode = iota
	hbinHeadersContentType
	hbinHeadersNone
)

type hbinRPCFields struct {
	code     grpcwire.Code
	nonempty bool
}

func hbinReadHeaderFields(r io.Reader, mode hbinHeaderReadMode, rpc *hbinRPCFields) ([]HTTPHeaderField, bool, bool, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, false, false, err
	}
	if present > 1 {
		return nil, false, false, fmt.Errorf("hbin: invalid header fields presence %d", present)
	}
	var fields []HTTPHeaderField
	if present == 1 {
		var count uint32
		if err := binary.Read(r, binary.BigEndian, &count); err != nil {
			return nil, false, false, err
		}
		if count > hbinMaxHeaderFields {
			return nil, false, false, fmt.Errorf("hbin: too many header fields: %d", count)
		}
		if mode == hbinHeadersAll {
			fields = make([]HTTPHeaderField, int(count))
		}
		if rpc != nil {
			rpc.nonempty = count != 0
		}
		for index := uint32(0); index < count; index++ {
			var name string
			var err error
			switch {
			case mode == hbinHeadersAll:
				name, err = hbinReadString(r)
			case rpc != nil || mode == hbinHeadersContentType && len(fields) == 0:
				name, err = hbinReadSummaryName(r, mode == hbinHeadersContentType && len(fields) == 0, rpc != nil)
			default:
				_, err = hbinReadStringValue(r, false)
			}
			if err != nil {
				return nil, false, false, err
			}
			if rpc != nil && name == "grpc-status" {
				value, err := hbinReadRPCCode(r)
				if err != nil {
					return nil, false, false, err
				}
				rpc.code.Add(value)
				continue
			}
			value, err := hbinReadStringValue(r, mode == hbinHeadersAll || name != "")
			if err != nil {
				return nil, false, false, err
			}
			if mode == hbinHeadersAll {
				fields[index] = HTTPHeaderField{Name: name, Value: value}
			} else if name != "" {
				fields = []HTTPHeaderField{{Name: name, Value: value}}
			}
		}
	}
	var truncated uint8
	if err := binary.Read(r, binary.BigEndian, &truncated); err != nil {
		return nil, false, false, err
	}
	if truncated > 1 {
		return nil, false, false, fmt.Errorf("hbin: invalid header fields truncated value %d", truncated)
	}
	var orderUnavailable uint8
	if err := binary.Read(r, binary.BigEndian, &orderUnavailable); err != nil {
		return nil, false, false, err
	}
	if orderUnavailable > 1 {
		return nil, false, false, fmt.Errorf(
			"hbin: invalid header order unavailable value %d",
			orderUnavailable,
		)
	}
	return fields, truncated == 1, orderUnavailable == 1, nil
}

// Skip all uninteresting or oversized names and values without allocating.
func hbinReadRPCCode(r io.Reader) (string, error) {
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return "", err
	}
	var digits [10]byte
	if length > uint32(len(digits)) {
		return "", hbinSkipBytes(r, length)
	}
	_, err := io.ReadFull(r, digits[:length])
	return string(digits[:length]), err
}

func hbinReadSummaryName(r io.Reader, contentType, status bool) (string, error) {
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return "", err
	}
	var name [len("Content-Type")]byte
	if (!contentType || length != uint32(len(name))) && (!status || length != uint32(len("grpc-status"))) {
		return "", hbinSkipBytes(r, length)
	}
	if _, err := io.ReadFull(r, name[:length]); err != nil {
		return "", err
	}
	if status && bytes.EqualFold(name[:length], []byte("grpc-status")) {
		return "grpc-status", nil
	}
	if contentType && bytes.EqualFold(name[:length], []byte("Content-Type")) {
		return string(name[:]), nil
	}
	return "", nil
}

func hbinWriteOptTrafficError(w io.Writer, e *TrafficError) error {
	if e == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := hbinWriteTime(w, e.Timestamp); err != nil {
		return err
	}
	return hbinWriteString(w, e.Error)
}

func hbinReadOptTrafficError(r io.Reader) (*TrafficError, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	t, err := hbinReadTime(r)
	if err != nil {
		return nil, err
	}
	msg, err := hbinReadString(r)
	if err != nil {
		return nil, err
	}
	return &TrafficError{Timestamp: t, Error: msg}, nil
}

func hbinWriteWebSocketMessage(w io.Writer, msg *WebSocketMessage) error {
	dir := uint8(0) // "send"
	if msg.Direction == "receive" {
		dir = 1
	}
	if err := binary.Write(w, binary.BigEndian, dir); err != nil {
		return err
	}
	mt := uint8(0) // "text"
	if msg.MsgType == "binary" {
		mt = 1
	}
	if err := binary.Write(w, binary.BigEndian, mt); err != nil {
		return err
	}
	if msg.spooled != nil {
		if err := hbinWriteSpooledPayload(w, msg.spooled, msg.DataSize); err != nil {
			return err
		}
	} else if err := hbinWriteBytes(w, string2Bytes(msg.Data)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, int32(msg.DataSize)); err != nil {
		return err
	}
	return hbinWriteOptTrafficError(w, msg.Error)
}

func hbinReadWebSocketMessage(r io.Reader, formatVersion uint16, selection *messageSelection, index int) (*WebSocketMessage, error) {
	var dir uint8
	if err := binary.Read(r, binary.BigEndian, &dir); err != nil {
		return nil, err
	}
	var mt uint8
	if err := binary.Read(r, binary.BigEndian, &mt); err != nil {
		return nil, err
	}
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	take := size
	if selection != nil && index != selection.index {
		if selection.load == nil || mt&1 != 0 && size > messagePreviewBytes {
			take = 0
		} else if size > messagePreviewBytes {
			take = messagePreviewBytes + 1
		}
	}
	dataBytes := make([]byte, take)
	if _, err := io.ReadFull(r, dataBytes); err != nil {
		return nil, err
	}
	if err := hbinSkipBytes(r, size-take); err != nil {
		return nil, err
	}
	var dataSize int32
	if err := binary.Read(r, binary.BigEndian, &dataSize); err != nil {
		return nil, err
	}
	e, err := hbinReadOptTrafficError(r)
	if err != nil {
		return nil, err
	}
	binaryMessage := mt&1 != 0
	if binaryMessage && formatVersion < 3 {
		dataBytes = decodeLegacyWebSocketPayload(dataBytes)
	}
	// dataBytes is freshly read and owned here, so the message can hold it
	// without a copy.
	msg := &WebSocketMessage{
		Data:     bytes2String(dataBytes),
		DataSize: int(dataSize),
		Error:    e,
	}
	if selection != nil && selection.load != nil && size > messagePreviewBytes {
		msg.Data = messagePreview(dataBytes)
		load := selection.load
		msg.Payload = &WebSocketPayload{Read: func(ctx context.Context) (string, error) {
			return load(ctx, index)
		}}
	}
	if dir == 0 {
		msg.Direction = "send"
	} else {
		msg.Direction = "receive"
	}
	if binaryMessage {
		msg.MsgType = "binary"
	} else {
		msg.MsgType = "text"
	}
	return msg, nil
}

// decodeLegacyWebSocketPayload restores a binary WebSocket payload that v1 and
// v2 files store as standard Base64. A payload that does not decode keeps its
// stored bytes, so one damaged message does not fail the whole entry.
func decodeLegacyWebSocketPayload(stored []byte) []byte {
	decoded := make([]byte, base64.StdEncoding.DecodedLen(len(stored)))
	n, err := base64.StdEncoding.Decode(decoded, stored)
	if err != nil {
		return stored
	}
	return decoded[:n]
}

// hbinWriteString writes u32(len) + UTF-8 bytes.
func hbinWriteString(w io.Writer, s string) error {
	b := string2Bytes(s)
	if err := binary.Write(w, binary.BigEndian, uint32(len(b))); err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	_, err := w.Write(b)
	return err
}

// hbinReadString reads a string written by hbinWriteString.
func hbinReadString(r io.Reader) (string, error) {
	return hbinReadStringValue(r, true)
}

func hbinReadStringValue(r io.Reader, retain bool) (string, error) {
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return "", err
	}
	if length == 0 {
		return "", nil
	}
	if !retain {
		return "", hbinSkipBytes(r, length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	// This allocation belongs only to the decoded string; no pool or writer
	// can mutate it. Avoid allocating its bytes a second time during scans.
	return bytes2String(buf), nil
}

// Consume the bytes rather than seeking: even discarded fields must detect
// truncation and propagate reader errors/cancellation. A history scan can
// discard directly from its existing buffer for every skipped header.
func hbinSkipBytes(r io.Reader, length uint32) error {
	if length == 0 {
		return nil
	}
	var n int64
	var err error
	if br, ok := r.(*bufio.Reader); ok && uint64(length) <= math.MaxInt {
		var discarded int
		discarded, err = br.Discard(int(length))
		n = int64(discarded)
	} else {
		n, err = io.CopyN(io.Discard, r, int64(length))
	}
	if err == io.EOF && n > 0 {
		return io.ErrUnexpectedEOF
	}
	return err
}

var errSpillSource = errors.New("unreadable capture payload")

// Distinguish failures of one cached source from errors writing the shared
// destination. Preserve the original error for callers of the HBIN writer.
type hbinSource struct{ io.Reader }

func (s hbinSource) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w: %w", errSpillSource, err)
	}
	return n, err
}

// hbinWriteSpooledPayload writes a spooled WebSocket payload as hbinWriteBytes
// would, streaming it from the cache file.
func hbinWriteSpooledPayload(w io.Writer, payload *spooledWebSocketPayload, size int) error {
	if err := binary.Write(w, binary.BigEndian, uint32(size)); err != nil {
		return err
	}
	n, err := io.Copy(w, hbinSource{io.NewSectionReader(payload.file, payload.offset, int64(size))})
	if err != nil {
		return fmt.Errorf("hbin: read spooled WebSocket payload: %w", err)
	}
	if n != int64(size) {
		return fmt.Errorf("%w: spooled WebSocket payload has %d bytes, want %d", errSpillSource, n, size)
	}
	return nil
}

func hbinWriteBytes(w io.Writer, b []byte) error {
	if err := binary.Write(w, binary.BigEndian, uint32(len(b))); err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	_, err := w.Write(b)
	return err
}

func hbinWriteFromReader(w io.Writer, r io.Reader, size int64) error {
	if r == nil || size < 0 {
		size = 0
	}
	if err := binary.Write(w, binary.BigEndian, uint32(size)); err != nil {
		return err
	}
	if size == 0 {
		return nil
	}
	// In-memory snapshots have a direct WriteTo path. Masking it would
	// force the zstd encoder to flush a block before every small body.
	// File-backed snapshots use Read, where a source error is retryable.
	if _, direct := r.(io.WriterTo); !direct {
		r = hbinSource{r}
	}
	n, err := io.Copy(w, r)
	if err == nil && n != size {
		return fmt.Errorf("%w: body has %d bytes, want %d", errSpillSource, n, size)
	}
	return err
}

// hbinReadBytes reads a byte slice written by hbinWriteBytes.
func hbinReadBytes(r io.Reader) ([]byte, error) {
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return nil, err
	}
	if length == 0 {
		return nil, nil
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// hbinBodyReader owns its freshly decoded payload. Only readBodyOfSize may
// transfer that allocation into an immutable view; other readers consume it
// normally. Neither decoder pools nor capture buffers own these bytes.
type hbinBodyReader struct {
	*bytes.Reader
	data []byte
}

func (r *hbinBodyReader) Close() error {
	r.Reset(nil)
	r.data = nil
	return nil
}

func hbinReadBytesAsReader(r io.Reader) (io.ReadCloser, int64, error) {
	data, err := hbinReadBytes(r)
	if err != nil {
		return nil, 0, err
	}
	return &hbinBodyReader{Reader: bytes.NewReader(data), data: data}, int64(len(data)), nil
}

// hbinWriteTime writes a time.Time as i64 Unix nanoseconds.
func hbinWriteTime(w io.Writer, t time.Time) error {
	return binary.Write(w, binary.BigEndian, t.UnixNano())
}

// hbinReadTime reads a time.Time from i64 Unix nanoseconds.
func hbinReadTime(r io.Reader) (time.Time, error) {
	var ns int64
	if err := binary.Read(r, binary.BigEndian, &ns); err != nil {
		return time.Time{}, err
	}
	// v1/v2 encode the zero time through UnixNano too. Restore that existing
	// representation instead of displaying its wrapped year-1754 timestamp.
	if ns == (time.Time{}).UnixNano() {
		return time.Time{}, nil
	}
	return time.Unix(0, ns).UTC(), nil
}

func string2Bytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

func bytes2String(b []byte) string {
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// hbinWriteStringSlice writes u16(count) + each string via hbinWriteString.
func hbinWriteStringSlice(w io.Writer, ss []string) error {
	if err := binary.Write(w, binary.BigEndian, uint16(len(ss))); err != nil {
		return err
	}
	for _, s := range ss {
		if err := hbinWriteString(w, s); err != nil {
			return err
		}
	}
	return nil
}

// hbinReadStringSlice reads a string slice written by hbinWriteStringSlice.
func hbinReadStringSlice(r io.Reader, retain bool) ([]string, error) {
	var count uint16
	if err := binary.Read(r, binary.BigEndian, &count); err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, nil
	}
	var ss []string
	if retain {
		ss = make([]string, 0, count)
	}
	for i := uint16(0); i < count; i++ {
		s, err := hbinReadStringValue(r, retain)
		if err != nil {
			return nil, err
		}
		if retain {
			ss = append(ss, s)
		}
	}
	return ss, nil
}

func hbinWriteOptTLSState(w io.Writer, t *TLSState) error {
	if t == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := hbinWriteString(w, t.ServerName); err != nil {
		return err
	}
	if err := hbinWriteStringSlice(w, t.SupportedALPN); err != nil {
		return err
	}
	if err := hbinWriteStringSlice(w, t.SupportedVersion); err != nil {
		return err
	}
	if err := hbinWriteStringSlice(w, t.SupportedCipherSuites); err != nil {
		return err
	}
	if err := hbinWriteString(w, t.SelectedALPN); err != nil {
		return err
	}
	if err := hbinWriteString(w, t.SelectedVersion); err != nil {
		return err
	}
	return hbinWriteString(w, t.SelectedCipherSuite)
}

func hbinReadOptTLSState(r io.Reader, summary, tcp bool) (*TLSState, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	var t TLSState
	var err error
	if t.ServerName, err = hbinReadStringValue(r, !summary); err != nil {
		return nil, err
	}
	if t.SupportedALPN, err = hbinReadStringSlice(r, !summary); err != nil {
		return nil, err
	}
	if t.SupportedVersion, err = hbinReadStringSlice(r, !summary); err != nil {
		return nil, err
	}
	if t.SupportedCipherSuites, err = hbinReadStringSlice(r, !summary); err != nil {
		return nil, err
	}
	if t.SelectedALPN, err = hbinReadStringValue(r, !summary || tcp); err != nil {
		return nil, err
	}
	if t.SelectedVersion, err = hbinReadStringValue(r, !summary); err != nil {
		return nil, err
	}
	if t.SelectedCipherSuite, err = hbinReadStringValue(r, !summary); err != nil {
		return nil, err
	}
	if summary && !tcp {
		return nil, nil
	}
	result := t
	return &result, nil
}

func hbinWriteOptServerCertificate(w io.Writer, c *ServerCertificate) error {
	if c == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, int32(c.Version)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, c.NotBeforeMicros); err != nil {
		return err
	}
	if err := binary.Write(w, binary.BigEndian, c.NotAfterMicros); err != nil {
		return err
	}
	for _, s := range []string{
		c.SerialNumber, c.SignatureAlgorithm,
		c.Sha1Fingerprint, c.Sha256Fingerprint,
	} {
		if err := hbinWriteString(w, s); err != nil {
			return err
		}
	}
	if err := hbinWriteOptPkixName(w, c.Subject); err != nil {
		return err
	}
	if err := hbinWriteOptPkixName(w, c.Issuer); err != nil {
		return err
	}
	if err := hbinWriteStringSlice(w, c.DNSNames); err != nil {
		return err
	}
	return hbinWriteStringSlice(w, c.IPAddresses)
}

func hbinReadOptServerCertificate(r io.Reader, retain bool) (*ServerCertificate, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	var c ServerCertificate
	var version int32
	if err := binary.Read(r, binary.BigEndian, &version); err != nil {
		return nil, err
	}
	c.Version = int(version)
	var err error
	var notBefore, notAfter int64
	if err := binary.Read(r, binary.BigEndian, &notBefore); err != nil {
		return nil, err
	}
	if err := binary.Read(r, binary.BigEndian, &notAfter); err != nil {
		return nil, err
	}
	c.NotBeforeMicros, c.NotAfterMicros = notBefore, notAfter
	if c.SerialNumber, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if c.SignatureAlgorithm, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if c.Sha1Fingerprint, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if c.Sha256Fingerprint, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if c.Subject, err = hbinReadOptPkixName(r, retain); err != nil {
		return nil, err
	}
	if c.Issuer, err = hbinReadOptPkixName(r, retain); err != nil {
		return nil, err
	}
	if c.DNSNames, err = hbinReadStringSlice(r, retain); err != nil {
		return nil, err
	}
	if c.IPAddresses, err = hbinReadStringSlice(r, retain); err != nil {
		return nil, err
	}
	if !retain {
		return nil, nil
	}
	result := c
	return &result, nil
}

func hbinWriteOptPkixName(w io.Writer, n *PkixName) error {
	if n == nil {
		return binary.Write(w, binary.BigEndian, uint8(0))
	}
	if err := binary.Write(w, binary.BigEndian, uint8(1)); err != nil {
		return err
	}
	for _, ss := range [][]string{
		n.Country, n.Organization, n.OrganizationalUnit,
		n.Locality, n.Province,
		n.StreetAddress, n.PostalCode,
	} {
		if err := hbinWriteStringSlice(w, ss); err != nil {
			return err
		}
	}
	if err := hbinWriteString(w, n.SerialNumber); err != nil {
		return err
	}
	return hbinWriteString(w, n.CommonName)
}

func hbinReadOptPkixName(r io.Reader, retain bool) (*PkixName, error) {
	var present uint8
	if err := binary.Read(r, binary.BigEndian, &present); err != nil {
		return nil, err
	}
	if present == 0 {
		return nil, nil
	}
	var n PkixName
	var err error
	for _, dst := range []*[]string{
		&n.Country, &n.Organization, &n.OrganizationalUnit,
		&n.Locality, &n.Province,
		&n.StreetAddress, &n.PostalCode,
	} {
		if *dst, err = hbinReadStringSlice(r, retain); err != nil {
			return nil, err
		}
	}
	if n.SerialNumber, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if n.CommonName, err = hbinReadStringValue(r, retain); err != nil {
		return nil, err
	}
	if !retain {
		return nil, nil
	}
	result := n
	return &result, nil
}
