package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const examplePath = "../../examples/tech-heavy.json"

const validPortfolio = `{"positions":[{"symbol":"SPY","quantity":"10","market_value":"5000.00","currency":"USD"}],"cash_ars":"0","cash_usd":"1000.00","fx_rate_ccl":"1762.00"}`

func TestReadPortfolio(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read the example: %v", err)
	}
	// Padding with spaces keeps the JSON valid and sets the size exactly.
	padded := func(n int) string { return validPortfolio + strings.Repeat(" ", n-len(validPortfolio)) }
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "the example portfolio", input: string(example)},
		{name: "a minimal portfolio", input: validPortfolio},
		{name: "exactly the size limit", input: padded(maxPortfolioBytes)},
		{name: "one byte over the limit", input: padded(maxPortfolioBytes + 1), wantErr: "larger than"},
		{name: "an unknown field", input: `{"positions":[],"fx_rate_ccl":"1","portfolio":{}}`, wantErr: `unknown field "portfolio"`},
		{name: "an unknown field in a position", input: `{"positions":[{"symbol":"SPY","bogus":1}],"fx_rate_ccl":"1"}`, wantErr: `unknown field "bogus"`},
		{name: "data after the object", input: validPortfolio + ` {}`, wantErr: "unexpected data"},
		{name: "garbage after the object", input: validPortfolio + `x`, wantErr: "unexpected data"},
		{name: "nothing", input: ``, wantErr: "decode the portfolio"},
		{name: "not JSON", input: `portfolio`, wantErr: "decode the portfolio"},
		{name: "an array", input: `[]`, wantErr: "decode the portfolio"},
		{name: "a wrong type", input: `{"positions":"SPY","fx_rate_ccl":"1"}`, wantErr: "decode the portfolio"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := readPortfolio(strings.NewReader(tt.input))
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("readPortfolio() error = %v; want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("readPortfolio() error = %v; want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// Bug it catches: an error that copies the portfolio back to the screen or to a
// log. A symbol and an amount are in the input, and neither may be in the error.
func TestReadPortfolioErrorsDoNotRepeatTheContent(t *testing.T) {
	t.Parallel()
	inputs := []string{
		`{"positions":[{"symbol":"SECRETSYM","quantity":"123456.789","market_value":"987654.321","currency":"USD","bogus":1}],"fx_rate_ccl":"1"}`,
		`{"positions":[{"symbol":"SECRETSYM","quantity":"123456.789","market_value":"987654.321","currency":"USD"}],"fx_rate_ccl":"1"} trailing`,
	}
	for _, in := range inputs {
		_, err := readPortfolio(strings.NewReader(in))
		if err == nil {
			t.Fatalf("readPortfolio(%.40q...) error = nil; want an error", in)
		}
		for _, secret := range []string{"SECRETSYM", "123456.789", "987654.321"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error %q repeats %q from the portfolio", err, secret)
			}
		}
	}
}

func TestReadPortfolioFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "portfolio.json")
	if err := os.WriteFile(path, []byte(validPortfolio), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	raw, err := readPortfolioFile(path)
	if err != nil || len(raw.Positions) != 1 || raw.Positions[0].Symbol != "SPY" {
		t.Errorf("readPortfolioFile() = %+v, %v; want the SPY portfolio", raw, err)
	}
	if _, err := readPortfolioFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("readPortfolioFile(missing) error = nil; want an error")
	}
	if _, err := readPortfolioFile(dir); err == nil {
		t.Error("readPortfolioFile(directory) error = nil; want an error")
	}
}

func attackWith(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = attack(t.Context(), append([]string{"--json"}, args...), strings.NewReader(stdin), &out, &errOut, false)
	return out.String(), errOut.String(), code
}

// The example file is the same portfolio as the fixture, so every source must
// give the same result, byte for byte.
func TestAttackSourcesGiveTheSameResult(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read the example: %v", err)
	}
	fromFixture, stderr, code := attackWith(t, "", "--fixture", "tech-heavy")
	if code != exitOK {
		t.Fatalf("--fixture = %d; stderr = %s", code, stderr)
	}
	fromFile, stderr, code := attackWith(t, "", "--file", examplePath)
	if code != exitOK {
		t.Fatalf("--file = %d; stderr = %s", code, stderr)
	}
	fromStdin, stderr, code := attackWith(t, string(example), "--stdin")
	if code != exitOK {
		t.Fatalf("--stdin = %d; stderr = %s", code, stderr)
	}
	if fromFile != fromFixture || fromStdin != fromFixture {
		t.Error("--file, --stdin and --fixture gave different results for the same portfolio")
	}
}

func TestAttackRejectsBadPortfolioSources(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		stdin   string
		args    []string
		wantErr string
	}{
		{name: "no source", wantErr: "one of --fixture, --file or --stdin is required"},
		{name: "fixture and file", args: []string{"--fixture", "tech-heavy", "--file", examplePath}, wantErr: "use only one"},
		{name: "fixture and stdin", args: []string{"--fixture", "tech-heavy", "--stdin"}, wantErr: "use only one"},
		{name: "file and stdin", args: []string{"--file", examplePath, "--stdin"}, wantErr: "use only one"},
		{name: "all three", args: []string{"--fixture", "tech-heavy", "--file", examplePath, "--stdin"}, wantErr: "use only one"},
		{name: "a missing file", args: []string{"--file", filepath.Join(os.TempDir(), "chaos-iol-no-such-file.json")}, wantErr: "open the portfolio file"},
		{name: "an unknown fixture", args: []string{"--fixture", "nope"}, wantErr: `unknown fixture "nope"`},
		{name: "an unknown field on stdin", stdin: `{"positions":[],"fx_rate_ccl":"1","extra":1}`, args: []string{"--stdin"}, wantErr: `unknown field "extra"`},
		{name: "a rate of zero", stdin: strings.Replace(validPortfolio, `"1762.00"`, `"0"`, 1), args: []string{"--stdin"}, wantErr: "fx_rate_ccl"},
		{name: "an empty portfolio", stdin: `{"positions":[],"fx_rate_ccl":"1762.00"}`, args: []string{"--stdin"}, wantErr: "empty"},
		{name: "a position with no quantity", stdin: strings.Replace(validPortfolio, `"quantity":"10"`, `"quantity":"0"`, 1), args: []string{"--stdin"}, wantErr: "quantity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := attackWith(t, tt.stdin, tt.args...)
			if code != exitUsage || !strings.Contains(stderr, tt.wantErr) {
				t.Errorf("attack %v = %d, stderr %q; want %d and %q", tt.args, code, stderr, exitUsage, tt.wantErr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q; want nothing when the input is invalid", stdout)
			}
		})
	}
}

// A portfolio the engine does not know must say so, as with the fixtures: the
// file path does not skip any warning.
func TestAttackFileWarnsAboutUnknownAssets(t *testing.T) {
	t.Parallel()
	in := strings.Replace(validPortfolio, `"SPY"`, `"NOTINCATALOG"`, 1)
	stdout, stderr, code := attackWith(t, in, "--stdin")
	if code != exitOK {
		t.Fatalf("attack --stdin = %d; stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "NOTINCATALOG is not in the catalog") {
		t.Errorf("the result has no warning about the unknown asset:\n%s", stdout)
	}
}
