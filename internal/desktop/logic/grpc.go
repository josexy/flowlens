package logic

import (
	"reflect"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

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
func (s *GRPCEditorState) Running() bool         { return s.Starting || s.Call != nil && !s.State.Terminal }
func equalGRPC(a, b proxyservice.GRPCDraft) bool { return reflect.DeepEqual(a, b) }
