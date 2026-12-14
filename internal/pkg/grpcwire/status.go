package grpcwire

import (
	"net/url"
	"strconv"
	"strings"
)

type Code struct {
	Value            uint32
	Present, Invalid bool
}

// Add records a grpc-status occurrence. Use the same parser when scanning
// compact history rows and when interpreting full ordered fields.
func (c *Code) Add(value string) {
	if c.Present || len(value) == 0 || len(value) > 10 || len(value) > 1 && value[0] == '0' {
		c.Invalid = true
	}
	c.Present = true
	if c.Invalid {
		return
	}
	n, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		c.Invalid = true
		return
	}
	c.Value = uint32(n)
}

func (c Code) Label() string {
	if c.Invalid || !c.Present {
		return "—"
	}
	names := [...]string{"OK", "CANCELLED", "UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND", "ALREADY_EXISTS", "PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "FAILED_PRECONDITION", "ABORTED", "OUT_OF_RANGE", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED"}
	n := strconv.FormatUint(uint64(c.Value), 10)
	if c.Value >= uint32(len(names)) {
		return n
	}
	return n + " " + names[c.Value]
}

// Final accepts an initial code only for an actual trailers-only response.
func Final(initial, trailers Code, hasTrailerBlock, hasPayload, truncated bool) Code {
	if truncated || initial.Present && (hasTrailerBlock || trailers.Present || hasPayload) {
		return Code{Invalid: true}
	}
	if trailers.Present {
		return trailers
	}
	return initial
}

func StatusMessage(value string) string {
	if !strings.Contains(value, "%") {
		return value
	}
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return value
	}
	return decoded
}
