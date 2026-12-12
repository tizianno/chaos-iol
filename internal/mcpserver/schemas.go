package mcpserver

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/shopspring/decimal"
)

// schemaFor builds the JSON Schema of T with decimal.Decimal advertised as a
// string. Without this the generator says "object" and a host would send an
// object for money fields.
func schemaFor[T any]() (*jsonschema.Schema, error) {
	return jsonschema.For[T](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[decimal.Decimal](): {Type: "string"},
		},
	})
}
