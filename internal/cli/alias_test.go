package cli

import (
	"strings"
	"testing"
)

// TestTheAliasRunsSnapHopMaps is Stack ADR 0022, decision 2: snaphop-maps 0.9.0's command lines run as
// `snaphop maps`, with the same flags and exit statuses, and every run first warns RENAMED.
func TestTheAliasRunsSnapHopMaps(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	cases := []struct {
		args []string
		code int
		says string
	}{
		{nil, exitOK, "Usage: snaphop maps COMMAND"},
		{[]string{"--pretty"}, exitOK, "Usage: snaphop maps COMMAND"},
		{[]string{"list-maps"}, exitOK, `{"maps":[]}`},
		{[]string{"--timeout", "5s", "list-maps"}, exitOK, `{"maps":[]}`},
		{[]string{"help"}, exitOK, "Usage: snaphop maps COMMAND"},
		{[]string{"help", "get-map"}, exitOK, "Usage: snaphop maps get-map"},
		{[]string{"version"}, exitOK, `"name":"snaphop"`},
		{[]string{"schema"}, exitOK, `"products"`},
		{[]string{"skill"}, exitOK, "name: snaphop"},
		{[]string{"credentials"}, exitOK, `"source":"token"`},
		{[]string{"frobnicate"}, exitUsage, ""},
		{[]string{"get-map"}, exitUsage, ""},
		{[]string{"withdraw-map", "m1"}, exitUsage, ""},
	}
	for _, tc := range cases {
		o := h.alias(tc.args...)
		if o.code != tc.code || !strings.Contains(o.stdout, tc.says) {
			t.Fatalf("snaphop-maps %v: exit %d\nstdout %s\nstderr %s", tc.args, o.code, o.stdout, o.stderr)
		}
		p := problem(t, o.renamed, "warning")
		if !strings.Contains(p.Message, "snaphop maps") || !strings.Contains(p.Message, AliasUntil) || !strings.Contains(p.Hint, "go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest") {
			t.Fatalf("warning %+v", p)
		}
	}
	if r := s.received()[0]; r.Tool != "list_maps" || r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("sent %+v", r)
	}
}

// TestTheAliasRefusesTheAPIKeyFlag: snaphop takes no secret on a command line, so --api-key, which
// 0.9.0 took with a warning, is refused with exit 2, sending nothing, and never shown.
func TestTheAliasRefusesTheAPIKeyFlag(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, never(t))
	for _, args := range [][]string{
		{"list-maps", "--api-key", otherToken},
		{"--api-key=" + otherToken, "list-maps"},
		{"-api-key", otherToken, "version"},
		{"get-map", "m1", "--api-key"},
	} {
		o := h.alias(args...)
		p := o.failure(t, exitUsage, "SECRET_ON_COMMAND_LINE")
		if !strings.Contains(p.Hint, "$SNAPHOP_TOKEN") || strings.Contains(o.stdout+o.stderr+o.renamed, otherToken) {
			t.Fatalf("%v: stderr %s", args, o.stderr)
		}
	}
	// A value that merely names the flag is a value.
	if o := h.alias("help", "--api-keys"); o.code != exitUsage {
		t.Fatalf("exit %d", o.code)
	}
}
