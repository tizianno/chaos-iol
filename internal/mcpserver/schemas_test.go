package mcpserver

import (
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// A host that follows an "object" schema would send an object for money.
func TestSchemaFor_DecimalFieldsAreStrings(t *testing.T) {
	t.Parallel()

	s, err := schemaFor[domain.RawPortfolio]()
	if err != nil {
		t.Fatalf("schemaFor[RawPortfolio]() error = %v; want nil", err)
	}
	for _, field := range []string{"cash_ars", "cash_usd", "fx_rate_ccl"} {
		prop, ok := s.Properties[field]
		if !ok {
			t.Fatalf("schema has no property %q", field)
		}
		if prop.Type != "string" {
			t.Errorf("schema type of %q = %q; want %q", field, prop.Type, "string")
		}
	}
	items := s.Properties["positions"].Items
	for _, field := range []string{"quantity", "market_value"} {
		if got := items.Properties[field].Type; got != "string" {
			t.Errorf("schema type of positions[].%s = %q; want %q", field, got, "string")
		}
	}
}
