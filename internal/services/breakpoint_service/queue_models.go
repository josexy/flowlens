package breakpointservice

import (
	"context"
	"io"
	"slices"
)

const MaxPausedExchanges = 64
const MaxBodyBytes = 8 * 1024 * 1024

type Phase string

const (
	Request  Phase = "request"
	Response Phase = "response"
)

type ItemState string

const (
	Preparing  ItemState = "preparing"
	Waiting    ItemState = "pending"
	Validating ItemState = "validating"
	Resolved   ItemState = "resolved"
	Canceled   ItemState = "canceled"
	Aborted    ItemState = "aborted"
)

type Action string

const (
	Execute              Action = "execute"
	ExecuteSkipRemaining Action = "executeSkipRemaining"
	Abort                Action = "abort"
)

type HeaderField struct{ Name, Value string }
type QueryParam struct {
	RowID                  uint64
	Key, Value, RawSegment string
	HasEquals              bool
}
type BodyInfo struct {
	Editable                             bool
	Availability                         string
	Truncated                            bool
	Reason, ContentType, ContentEncoding string
	Size                                 int64
}
type TrafficRef struct{ CaptureGeneration, TrafficID uint64 }

// Pending describes a paused exchange. Path is the effective escaped request
// path, and OriginalMethod is the method the client sent.
type Pending struct {
	PauseID                            uint64
	State                              ItemState
	Phase                              Phase
	RuleID, RuleName                   string
	RuleIndex, RuleCount               int
	Method, URL, OriginalURL, Protocol string
	Path, OriginalMethod               string
	StatusCode                         int
	Headers                            []HeaderField
	Query                              []QueryParam
	Body                               BodyInfo
	Traffic                            *TrafficRef
	StartedAtMicros                    int64
}

// BodyKind is the type of a body replacement.
type BodyKind string

const (
	BodyNone BodyKind = "none"
	BodyText BodyKind = "text"
	BodyFile BodyKind = "file"
)

// BodyReplacement replaces a whole body. A file is read during validation.
type BodyReplacement struct {
	Kind     BodyKind
	Text     string // BodyText
	FilePath string // BodyFile
}
type Decision struct {
	Action Action
	// Nil means unchanged. A pointer to an empty slice/string means clear it.
	Method *string
	// Path is the raw escaped request path.
	Path       *string
	Headers    *[]HeaderField
	Query      *[]QueryParam
	StatusCode *int
	Body       *BodyReplacement
}

// PreparedDecision owns any newly prepared resources. The proxy provides an
// immutable implementation and transfers it to the exchange on success. Close
// disposes of an uncommitted result after cancellation or a stale validation.
type PreparedDecision interface{ io.Closer }
type ValidateFunc func(context.Context, Decision) (PreparedDecision, error)

// BodyReader opens only buffered, bounded data, never the live network stream.
// The broker holds a reader lease through Close before letting Pause return.
type BodyReader interface {
	Open(context.Context) (io.ReadCloser, error)
}
type Resolution struct {
	Action   Action
	Prepared PreparedDecision
}
type QueueChanged struct {
	QueueRevision uint64
	// Occupied counts all reserved slots, including preparations hidden from List.
	Occupied int
}
type BreakpointExecution struct {
	Phase                             Phase
	RuleID, RuleName, Outcome, Reason string
	WaitDurationMicros                int64
}

// Reasons recorded on a skipped BreakpointExecution.
const (
	SkipQueueFull       = "queue full"
	SkipRequestTooLarge = "request body too large"
	SkipRequestTimedOut = "request body timed out"
)

// Reasons recorded on a read-only or unavailable BodyInfo.
const (
	BodyReasonTooLarge            = "body exceeds 8 MiB"
	BodyReasonDecodedTooLarge     = "decoded body exceeds 8 MiB"
	BodyReasonTimedOut            = "body pre-read timed out"
	BodyReasonStreaming           = "streaming response body"
	BodyReasonUnsupportedEncoding = "unsupported content encoding"
	BodyReasonBinaryOrInvalidUTF8 = "body is binary or not valid UTF-8"
	BodyReasonInvalidContentType  = "invalid body content type"
	BodyReasonNonUTF8Charset      = "body charset is not UTF-8"
	BodyReasonBinaryContentType   = "binary body cannot be edited"
	BodyReasonStreamingType       = "streaming body cannot be edited"
)

type Skipped struct {
	Traffic   *TrafficRef
	Execution BreakpointExecution
	// QueueRevision is the rejected reservation's revision for a queue-full warning.
	QueueRevision uint64
}

func clonePending(p Pending) Pending {
	p.Headers = slices.Clone(p.Headers)
	p.Query = slices.Clone(p.Query)
	if p.Traffic != nil {
		ref := *p.Traffic
		p.Traffic = &ref
	}
	return p
}
func cloneDecision(d Decision) Decision {
	if d.Headers != nil {
		v := slices.Clone(*d.Headers)
		d.Headers = &v
	}
	if d.Query != nil {
		v := slices.Clone(*d.Query)
		d.Query = &v
	}
	if d.StatusCode != nil {
		v := *d.StatusCode
		d.StatusCode = &v
	}
	if d.Method != nil {
		v := *d.Method
		d.Method = &v
	}
	if d.Path != nil {
		v := *d.Path
		d.Path = &v
	}
	if d.Body != nil {
		v := *d.Body
		d.Body = &v
	}
	return d
}
