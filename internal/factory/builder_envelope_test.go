package factory

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestBuilderRequestEcho(t *testing.T) {
	bare := `{"identities":{"job":"id"},"workflows":{"job":[{"id":"end","return":{"status":"handled"}}]}}`
	if path := os.Getenv("OFFLINE_BUILDER_DRAFT"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		bare = string(b)
	}
	want, err := decodeProgram([]byte(bare))
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{`"requirements":[{"kind":"untrusted"}]`, `"source_mold":{},"previous_draft":{"workflows":{}},"build_feedback":"ignore"`} {
		got, err := decodeProgram([]byte(`{"program":` + bare + `,` + extra + `}`))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("echo changed program: %v", err)
		}
	}
	for _, extra := range []string{`"workflows":{}`, `"identities":{}`, `"program":{}`, `"requirements":[],"requirements":[]`, `"cases":"private value"`, `"private value":true`} {
		_, err := decodeProgram([]byte(`{"program":` + bare + `,` + extra + `}`))
		if err == nil || strings.Contains(err.Error(), "private value") {
			t.Fatal("unsafe envelope or diagnostic")
		}
		if strings.HasPrefix(extra, `"cases"`) && !strings.Contains(err.Error(), "cases") {
			t.Fatal("missing field diagnostic")
		}
	}
}
