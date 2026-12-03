package breakpointservice

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

// EditableMethods are the methods a paused request can change to. HEAD is
// left out because changing to or from it changes response framing.
var EditableMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE"}

// IsHEADChange reports whether a method change is to or from HEAD.
func IsHEADChange(from, to string) bool {
	return from != to && (from == "HEAD" || to == "HEAD")
}

// EditableStatusCodes are the registered status codes in 200–599 that a paused
// response can change to.
var EditableStatusCodes = []int{
	200, 201, 202, 203, 204, 205, 206, 207, 208, 226,
	300, 301, 302, 303, 304, 305, 307, 308,
	400, 401, 402, 403, 404, 405, 406, 407, 408, 409, 410, 411, 412, 413, 414, 415, 416, 417, 418,
	421, 422, 423, 424, 425, 426, 428, 429, 431, 451,
	500, 501, 502, 503, 504, 505, 506, 507, 508, 510, 511,
}

// IsEditableStatus reports whether code is a registered status a response can
// change to.
func IsEditableStatus(code int) bool {
	_, found := slices.BinarySearch(EditableStatusCodes, code)
	return found
}

// ParseQuery splits a raw query into rows numbered from 1, keeping each raw
// segment. A key or value that does not decode is kept as raw text.
func ParseQuery(raw string) []QueryParam {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "&")
	rows := make([]QueryParam, len(parts))
	for i, part := range parts {
		key, value, equals := decodeQuerySegment(part)
		rows[i] = QueryParam{RowID: uint64(i + 1), Key: key, Value: value, RawSegment: part, HasEquals: equals}
	}
	return rows
}

func decodeQuerySegment(part string) (key, value string, equals bool) {
	key, value, equals = strings.Cut(part, "=")
	if decoded, err := url.QueryUnescape(key); err == nil {
		key = decoded
	}
	if decoded, err := url.QueryUnescape(value); err == nil {
		value = decoded
	}
	return key, value, equals
}

// FormatQuery builds the raw query for edited rows. A row whose RowID names an
// unchanged original row keeps that row's raw segment. Otherwise a row whose
// RawSegment is valid raw query text that decodes to the row is sent as
// written, and any other row is encoded. Callers leave out blank added rows.
func FormatQuery(original, edited []QueryParam) (string, error) {
	byID := make(map[uint64]QueryParam, len(original))
	for _, row := range original {
		byID[row.RowID] = row
	}
	seen := make(map[uint64]bool, len(edited))
	parts := make([]string, 0, len(edited))
	for _, row := range edited {
		if row.RowID == 0 || seen[row.RowID] {
			return "", errors.New("query row IDs must be unique and nonzero")
		}
		seen[row.RowID] = true
		if old, ok := byID[row.RowID]; ok && old.Key == row.Key && old.Value == row.Value && old.HasEquals == row.HasEquals {
			parts = append(parts, old.RawSegment)
			continue
		}
		if validRawQuerySegment(row.RawSegment) {
			if key, value, equals := decodeQuerySegment(row.RawSegment); key == row.Key && value == row.Value && equals == row.HasEquals {
				parts = append(parts, row.RawSegment)
				continue
			}
		}
		part := url.QueryEscape(row.Key)
		if row.HasEquals || row.Value != "" {
			part += "=" + url.QueryEscape(row.Value)
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "&"), nil
}

// validRawQuerySegment reports whether s can appear in a request target as one
// query segment: printable ASCII without '&' or '#', and well-formed escapes.
func validRawQuerySegment(s string) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c <= ' ' || c >= 0x7f || c == '&' || c == '#':
			return false
		case c == '%':
			if i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
				return false
			}
		}
	}
	return true
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}
