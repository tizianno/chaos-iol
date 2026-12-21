package proposal

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/fit"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

func sampleEntries() []Entry {
	kept := Kept(plan.Target{Symbol: "ALUA", Method: plan.MethodKeep, Native: domain.ARS}, betas{domain.FactorFXCCL: 1}, "no ADR")
	reg := Regression(usdTarget(), betas{domain.FactorUSTech: 1.45}, []fit.WindowResult{window(5, 0.8, 0.5, -0.001, 1.4)})
	return []Entry{reg, kept}
}

func TestDocumentIsSortedStableAndStrict(t *testing.T) {
	t.Parallel()
	asOf := time.Date(2026, 12, 12, 23, 30, 0, 0, time.FixedZone("x", -3*3600))
	doc := NewDocument(asOf, []string{"a1", "a2"}, sampleEntries(), nil)
	a, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	b, err := NewDocument(asOf, []string{"a1", "a2"}, sampleEntries(), nil).Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Error("two documents from the same input differ")
	}
	if !bytes.HasSuffix(a, []byte("}\n")) {
		t.Error("document does not end with a newline")
	}

	// No null: a consumer must see [] and {} for empty lists and maps.
	if strings.Contains(string(a), "null") {
		t.Errorf("document has a null:\n%s", a)
	}
	if strings.Contains(string(a), "-0,") || strings.Contains(string(a), "-0\n") {
		t.Errorf("document has a negative zero:\n%s", a)
	}

	var got Document
	dec := json.NewDecoder(bytes.NewReader(a))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AsOf != "2026-12-13" {
		t.Errorf("AsOf = %q; want 2026-12-13, the UTC date of the instant", got.AsOf)
	}
	if len(got.Assets) != 2 || got.Assets[0].Symbol != "ALUA" || got.Assets[1].Symbol != "NVDA" {
		t.Fatalf("assets = %+v; want ALUA then NVDA", got.Assets)
	}
	if !got.Assets[0].Kept || got.Assets[0].Method != "keep" || len(got.Assets[0].Warnings) != 1 {
		t.Errorf("ALUA = %+v; want kept, method keep, one warning", got.Assets[0])
	}
	nvda := got.Assets[1]
	if nvda.Method != "regression" || nvda.Ticker != "NVDA" || nvda.Kept {
		t.Errorf("NVDA = %+v", nvda)
	}
	if len(nvda.Changes) == 0 || len(nvda.Windows) != 1 {
		t.Errorf("NVDA changes %d, windows %d; want some changes and one window", len(nvda.Changes), len(nvda.Windows))
	}
}

// Bug it catches: a document that changes after it was built because the caller
// reuses its slice of assumptions.
func TestDocumentCopiesAssumptions(t *testing.T) {
	t.Parallel()
	assumptions := []string{"one"}
	doc := NewDocument(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), assumptions, nil, nil)
	assumptions[0] = "changed"
	if doc.Assumptions[0] != "one" {
		t.Errorf("Assumptions[0] = %q; want one", doc.Assumptions[0])
	}
	if doc.Assets == nil {
		t.Error("Assets is nil; want an empty list")
	}
}
