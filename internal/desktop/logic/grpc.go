package logic

import (
	"reflect"
	"strings"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// SplitGRPCEndpoint separates only the schemes the gRPC editor can select.
// Leave incomplete addresses and unsupported schemes visible for editing.
func SplitGRPCEndpoint(raw string) (scheme, address string) {
	if prefix, rest, ok := strings.Cut(raw, "://"); ok {
		prefix = strings.ToLower(prefix)
		if prefix == "http" || prefix == "https" {
			return prefix, rest
		}
	}
	return "", raw
}

// GRPCEditorState keeps serializable draft data separate from tab-local calls.
type GRPCEditorState struct {
	Draft                             proxyservice.GRPCDraft
	Metadata                          []EditableRow
	InputPane, ResultPane             string
	Call                              *proxyservice.GRPCCall
	Current                           proxyservice.GRPCDraft
	State                             proxyservice.GRPCState
	Starting, Submitting, Discovering bool
	Problem                           string
}

func NewGRPCEditor(draft proxyservice.GRPCDraft) *GRPCEditorState {
	s := &GRPCEditorState{Draft: draft, InputPane: "input", ResultPane: "messages"}
	for _, field := range draft.Metadata {
		s.Metadata = append(s.Metadata, EditableRow{Key: field.Name, Value: field.Value, Enabled: field.Enabled})
	}
	s.Draft.Metadata = nil
	return s
}

func (s *GRPCEditorState) Snapshot() proxyservice.GRPCDraft {
	d := s.Draft
	for _, row := range s.Metadata {
		if row.Key == "" && row.Value == "" {
			continue
		}
		d.Metadata = append(d.Metadata, proxyservice.GRPCMetadata{Name: row.Key, Value: row.Value, Enabled: row.Enabled})
	}
	return d
}

// ErrorDetails includes failures delivered asynchronously after Start returned.
// A final RPC failure takes precedence over an earlier rejected stream input.
func (s *GRPCEditorState) ErrorDetails() string {
	if s.State.Terminal && s.State.Code.Value != 0 {
		if s.State.Message != "" {
			return s.State.Message
		}
		return s.State.Code.Label()
	}
	return s.Problem
}

func (s *GRPCEditorState) Running() bool         { return s.Starting || s.Call != nil && !s.State.Terminal }
func equalGRPC(a, b proxyservice.GRPCDraft) bool { return reflect.DeepEqual(a, b) }
