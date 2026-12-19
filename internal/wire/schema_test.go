package wire

import "testing"

func TestAdvertisedSchemaConstraints(t *testing.T) {
	def := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"query", "amount", "items"}, "properties": map[string]any{
		"query":  map[string]any{"type": "string", "minLength": 1, "maxLength": 3},
		"amount": map[string]any{"type": "integer", "minimum": 0, "maximum": 100},
		"items":  map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object", "required": []string{"mode"}, "properties": map[string]any{"mode": map[string]any{"enum": []any{"safe", nil}}}, "additionalProperties": false}},
	}}
	for _, test := range []struct {
		name  string
		value any
		ok    bool
	}{
		{"valid", map[string]any{"query": "abc", "amount": 100, "items": []any{map[string]any{"mode": "safe"}}}, true},
		{"nullable-enum", map[string]any{"query": "a", "amount": 0, "items": []any{map[string]any{"mode": nil}}}, true},
		{"empty", map[string]any{"query": "", "amount": 0, "items": []any{map[string]any{"mode": "safe"}}}, false},
		{"long", map[string]any{"query": "abcd", "amount": 0, "items": []any{map[string]any{"mode": "safe"}}}, false},
		{"fraction", map[string]any{"query": "a", "amount": 0.5, "items": []any{map[string]any{"mode": "safe"}}}, false},
		{"negative", map[string]any{"query": "a", "amount": -1, "items": []any{map[string]any{"mode": "safe"}}}, false},
		{"nested", map[string]any{"query": "a", "amount": 0, "items": []any{map[string]any{"mode": "unsafe"}}}, false},
		{"wrong-type", map[string]any{"query": 5, "amount": 0, "items": []any{}}, false},
		{"missing", map[string]any{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateSchema(def, test.value); (err == nil) != test.ok {
				t.Fatal(err)
			}
		})
	}
	if ValidateSchema(map[string]any{"$ref": "file:///etc/passwd"}, nil) == nil {
		t.Fatal("external ref accepted")
	}
	if ValidateSchema(map[string]any{"$schema": "https://invalid.example/dialect"}, nil) == nil {
		t.Fatal("unknown dialect accepted")
	}
}
