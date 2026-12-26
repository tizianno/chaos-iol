package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
)

func catalogIDs(t *testing.T) []string {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	var ids []string
	for _, s := range c.Scenarios() {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestScenariosJSON(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if got := run(t.Context(), []string{"scenarios", "--json"}, &stdout, &stderr); got != exitOK {
		t.Fatalf("run(scenarios --json) = %d; want %d; stderr = %s", got, exitOK, stderr.String())
	}
	var list domain.ScenarioList
	dec := json.NewDecoder(&stdout)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&list); err != nil {
		t.Fatalf("decode scenarios --json: %v", err)
	}
	var ids []string
	for _, s := range list.Scenarios {
		ids = append(ids, s.ID)
		if len(s.Shocks) == 0 || s.Name == "" {
			t.Errorf("scenario %q has no name or no shocks: %+v", s.ID, s)
		}
	}
	if list.SchemaVersion != domain.SchemaVersion || !slices.Equal(ids, catalogIDs(t)) {
		t.Errorf("scenarios --json = schema %q, ids %v; want schema %q and the catalog order %v", list.SchemaVersion, ids, domain.SchemaVersion, catalogIDs(t))
	}
}

// The plain list is what scripts already read, so --json must not change it.
func TestScenariosPlainListIsUnchanged(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if got := run(t.Context(), []string{"scenarios"}, &stdout, &stderr); got != exitOK {
		t.Fatalf("run(scenarios) = %d; want %d", got, exitOK)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	ids := catalogIDs(t)
	if len(lines) != len(ids) {
		t.Fatalf("scenarios printed %d lines; want %d", len(lines), len(ids))
	}
	for i, line := range lines {
		id, name, ok := strings.Cut(line, "\t")
		if !ok || id != ids[i] || name == "" {
			t.Errorf("line %d = %q; want %q, a tab and the name", i, line, ids[i])
		}
	}
}

func TestScenariosRejectsBadArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"scenarios", "extra"}, {"scenarios", "--json", "extra"}, {"scenarios", "--nope"}} {
		var stdout, stderr bytes.Buffer
		if got := run(t.Context(), args, &stdout, &stderr); got != exitUsage {
			t.Errorf("run(%v) = %d; want %d", args, got, exitUsage)
		}
	}
}

func attackJSON(t *testing.T, args ...string) (domain.AttackResult, int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	all := append([]string{"attack", "--fixture", "tech-heavy", "--json"}, args...)
	code := run(t.Context(), all, &stdout, &stderr)
	var res domain.AttackResult
	if code == exitOK {
		if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
			t.Fatalf("decode attack --json: %v", err)
		}
	}
	return res, code, stderr.String()
}

func resultIDs(res domain.AttackResult) []string {
	var ids []string
	for _, s := range res.Scenarios {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestAttackScenarios(t *testing.T) {
	t.Parallel()
	all, code, _ := attackJSON(t)
	if code != exitOK || len(all.Scenarios) != len(catalogIDs(t)) {
		t.Fatalf("attack without --scenarios = %d, %d scenarios; want every scenario", code, len(all.Scenarios))
	}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"two scenarios", []string{"--scenarios", "us_tech_crash,fx_jump_25"}, []string{"fx_jump_25", "us_tech_crash"}},
		{"one scenario", []string{"--scenarios", "us_tech_crash"}, []string{"us_tech_crash"}},
		{"spaces around an id are ignored", []string{"--scenarios", " us_tech_crash , fx_jump_25 "}, []string{"fx_jump_25", "us_tech_crash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, code, stderr := attackJSON(t, tt.args...)
			if code != exitOK {
				t.Fatalf("attack %v = %d; stderr = %s", tt.args, code, stderr)
			}
			if got := resultIDs(res); !slices.Equal(got, tt.want) {
				t.Errorf("attack %v ran %v; want %v", tt.args, got, tt.want)
			}
			if !slices.Contains(tt.want, res.WorstScenarioID) {
				t.Errorf("worst scenario %q is not one of the scenarios asked for %v", res.WorstScenarioID, tt.want)
			}
		})
	}
}

// Bug it catches: a wrong scenario list reaching the engine, or a usage error
// reported as a runtime failure that a script cannot tell apart.
func TestAttackScenariosRejectsBadInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		value   string
		wantErr string
	}{
		{"unknown id", "us_tech_crash,nope", `"nope"`},
		{"repeated id", "us_tech_crash,us_tech_crash", "listed twice"},
		{"trailing comma", "us_tech_crash,", "empty id"},
		{"empty value", "", "empty id"},
		{"only a comma", ",", "empty id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, code, stderr := attackJSON(t, "--scenarios", tt.value)
			if code != exitUsage || !strings.Contains(stderr, tt.wantErr) {
				t.Errorf("attack --scenarios %q = %d, stderr %q; want %d and %q", tt.value, code, stderr, exitUsage, tt.wantErr)
			}
		})
	}
	_, _, stderr := attackJSON(t, "--scenarios", "nope")
	for _, id := range catalogIDs(t) {
		if !strings.Contains(stderr, id) {
			t.Errorf("the unknown-scenario error does not list %q as available: %q", id, stderr)
		}
	}
}
