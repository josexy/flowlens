package protoschema

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func templateSchema(t *testing.T, source string) *Schema {
	t.Helper()
	root := t.TempDir()
	put(t, root, "template.proto", source+` service Example { rpc Create(Input) returns (Input); }`)
	s, err := Compile(t.Context(), []string{root}, []string{"template.proto"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func checkTemplate(t *testing.T, source, want string) {
	t.Helper()
	s := templateSchema(t, source)
	got, err := s.Template("/Example/Create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ParseJSON("Input", []byte(got)); err != nil {
		t.Fatalf("invalid request template: %v\n%s", err, got)
	}
	var actual, expected any
	if err := json.Unmarshal([]byte(got), &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestTemplateNestedExamples(t *testing.T) {
	checkTemplate(t, `syntax="proto3";
		enum State { IDLE=0; RUNNING=1; }
		message Detail { int64 user_id=1; optional string note=2; }
		message Item { Detail detail=1; repeated State states=2; }
		message Input {
			Item current=1; Item other=2;
			repeated Item items=3; map<string,Item> lookup=4;
			repeated bytes chunks=5; map<bool,uint64> counts=6;
			map<int32,bool> flags=7; repeated string labels=8 [json_name="tags"];
		}`, `{
			"current":{"detail":{"userId":"0"},"states":["IDLE"]},
			"other":{"detail":{"userId":"0"},"states":["IDLE"]},
			"items":[{"detail":{"userId":"0"},"states":["IDLE"]}],
			"lookup":{"key":{"detail":{"userId":"0"},"states":["IDLE"]}},
			"chunks":[""],"counts":{"false":"0"},"flags":{"0":false},"tags":[""]
		}`)
}

func TestTemplateFieldPresence(t *testing.T) {
	checkTemplate(t, `syntax="proto3";
		message Detail { oneof choice { bool flag=7; string name=1; } }
		message Input {
			optional string note=1; optional Detail extra=2;
			oneof target { Detail detail=8; string id=3; }
			oneof address { string email=9; string phone=4; }
		}`, `{"detail":{"flag":false},"email":""}`)
	checkTemplate(t, `syntax="proto2";
		message Child { required int32 count=1 [default=3]; }
		message Input {
			required Child child=1; optional Child extra=2; optional int32 age=3 [default=9];
			oneof choice { int32 code=4; string label=5; }
		}`, `{"child":{"count":3},"code":0}`)
}

func TestTemplateWellKnownTypes(t *testing.T) {
	checkTemplate(t, `syntax="proto3";
		import "google/protobuf/any.proto";
		import "google/protobuf/field_mask.proto";
		import "google/protobuf/struct.proto";
		import "google/protobuf/timestamp.proto";
		import "google/protobuf/wrappers.proto";
		message Input {
			google.protobuf.Any data=1; google.protobuf.FieldMask mask=2;
			repeated google.protobuf.Timestamp times=3;
			map<string,google.protobuf.Int64Value> ids=4;
			google.protobuf.Value value=5; google.protobuf.Struct props=6;
			google.protobuf.ListValue values=7;
		}`, `{"data":{},"mask":"","times":["1970-01-01T00:00:00Z"],"ids":{"key":"0"},
			"value":null,"props":{"key":null},"values":[null]}`)
}

func TestTemplateRecursion(t *testing.T) {
	checkTemplate(t, `syntax="proto3";
		message Input { string name=1; repeated Input children=2; map<string,Input> links=3; }`,
		`{"name":"","children":[{"name":"","children":[],"links":{}}],
			"links":{"key":{"name":"","children":[],"links":{}}}}`)
	checkTemplate(t, `syntax="proto3";
		message Input { int32 id=1; Child child=2; }
		message Child { Input parent=1; }`, `{"id":0,"child":{"parent":{"id":0}}}`)
}

func TestTemplateLimits(t *testing.T) {
	// A small descriptor can expand into a deep chain or a very wide tree.
	for _, tc := range []struct {
		name                      string
		depth, branches, nameSize int
	}{
		{"depth", MaxDepth, 1, 1},
		{"fields", 13, 2, 1},
		{"bytes", 12, 2, 2048},
		{"formatted bytes", 12, 2, 2020},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source strings.Builder
			source.WriteString(`syntax="proto3"; message Input { M1 root=1; }`)
			for i := 1; i < tc.depth; i++ {
				fmt.Fprintf(&source, "message M%d {", i)
				for j := 1; j <= tc.branches; j++ {
					fmt.Fprintf(&source, "M%d f%d=%d;", i+1, j, j)
				}
				source.WriteString("}")
			}
			fmt.Fprintf(&source, `message M%d { string text=1 [json_name="%s"]; }`, tc.depth, strings.Repeat("x", tc.nameSize))
			s := templateSchema(t, source.String())
			if got, err := s.Template("/Example/Create"); !errors.Is(err, ErrExpansion) || got != "" {
				t.Fatalf("got %d bytes and %v, want expansion error", len(got), err)
			}
		})
	}
}
