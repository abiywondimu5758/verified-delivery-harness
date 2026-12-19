package wire

import (
	"encoding/json"
	"errors"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type closedSchemaLoader struct{}

func (closedSchemaLoader) Load(string) (any, error) {
	return nil, errors.New("external schema references are unavailable")
}

// ValidateSchema uses the advertised dialect and local references only.
func ValidateSchema(def map[string]any, value any) error {
	raw, err := json.Marshal(def)
	if err != nil {
		return errors.New("invalid service schema")
	}
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return errors.New("invalid service schema")
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(closedSchemaLoader{})
	compiler.AssertFormat()
	if err := compiler.AddResource("https://schema.invalid/service", doc); err != nil {
		return errors.New("invalid service schema")
	}
	compiled, err := compiler.Compile("https://schema.invalid/service")
	if err != nil {
		return errors.New("unsupported or invalid service schema")
	}
	raw, err = json.Marshal(value)
	if err != nil {
		return errors.New("invalid service value")
	}
	var normalized any
	if json.Unmarshal(raw, &normalized) != nil {
		return errors.New("invalid service value")
	}
	if compiled.Validate(normalized) != nil {
		return errors.New("service value violates advertised schema")
	}
	return nil
}
