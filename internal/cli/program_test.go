package cli

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata
var testdata embed.FS

// TestEveryRunSaysItIsDeprecated is Stack ADR 0022, decision 2: every run, whatever it does and however
// it ends, first writes the DEPRECATED warning naming snaphop-cli, which leaves the exit status alone.
func TestEveryRunSaysItIsDeprecated(t *testing.T) {
	t.Parallel()
	s := newService(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	h := newHarness(t, s)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	cases := []struct {
		args []string
		code int
	}{
		{nil, exitOK}, {[]string{"version"}, exitOK}, {[]string{"list-maps"}, exitOK},
		{[]string{"frobnicate"}, exitUsage}, {[]string{"--frobnicate"}, exitUsage}, {[]string{"get-map"}, exitUsage},
	}
	for _, tc := range cases {
		o := h.run(tc.args...) // run checks the warning comes first
		p := problem(t, o.deprecation, "warning")
		if o.code != tc.code || !strings.Contains(p.Message, Successor) || !strings.Contains(p.Message, "0.9.0 is its last release") ||
			!strings.Contains(p.Hint, "go install "+Successor+"/cmd/snaphop@latest") || !strings.Contains(p.Hint, "changes no exit status") {
			t.Fatalf("%v: exit %d, warning %+v", tc.args, o.code, p)
		}
		if strings.Contains(o.stderr, "DEPRECATED") {
			t.Fatalf("%v: the warning is written twice: %s", tc.args, o.stderr)
		}
	}
}

// TestTheModuleIsDeprecated: go install and go get report the comment while 0.9.0 is the newest tag.
func TestTheModuleIsDeprecated(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "// Deprecated: use " + Successor + "\nmodule github.com/snaphop/snaphop-maps-cli\n"; !strings.HasPrefix(string(data), want) {
		t.Fatalf("go.mod starts %q, want %q", string(data)[:min(len(data), 120)], want)
	}
}

func TestCredentialsNeverShowsTheToken(t *testing.T) {
	t.Parallel()
	s := newService(t, never(t))
	h := newHarness(t, s)
	out := h.run("credentials").success(t)
	if out["keySource"] != "none" || out["url"] != s.server.URL || out["endpoint"] != s.server.URL+"/mcp" || len(out) != 3 {
		t.Fatalf("credentials = %v", out)
	}
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	o := h.run("credentials")
	if out := o.success(t); out["keySource"] != "token" || strings.Contains(o.stdout, "sh_") || o.stderr != "" {
		t.Fatalf("credentials = %s, stderr %s", o.stdout, o.stderr)
	}
	o = h.run("credentials", "--api-key", "sh_flag_token", "--url", "http://127.0.0.1:1")
	if out := o.success(t); out["keySource"] != "flag" || strings.Contains(o.stdout+o.stderr, "sh_flag") {
		t.Fatalf("credentials = %s, stderr %s", o.stdout, o.stderr)
	}
	// Without $SNAPHOP_MAPS_URL, the default is SnapHop Maps behind the control plane.
	delete(h.vars, "SNAPHOP_MAPS_URL")
	if out := h.run("credentials").success(t); out["url"] != DefaultURL || out["endpoint"] != DefaultURL || out["keySource"] != "token" {
		t.Fatalf("credentials = %v", out)
	}
}

// TestTheAPIKeyFlagWarns is Stack ADR 0022, decision 2: --api-key still takes a token, and every use
// says that a secret on a command line reaches shell history and the list of processes.
func TestTheAPIKeyFlagWarns(t *testing.T) {
	t.Parallel()
	s := newService(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	h := newHarness(t, s)
	for _, args := range [][]string{{"list-maps", "--api-key", controlPlaneToken}, {"--api-key=" + controlPlaneToken, "list-maps"}, {"version", "--api-key", "x"}} {
		o := h.run(args...)
		o.success(t)
		p := problem(t, strings.TrimSpace(o.stderr), "warning")
		if p.Code != "SECRET_ON_COMMAND_LINE" || !strings.Contains(p.Hint, "$SNAPHOP_TOKEN") || strings.Contains(o.stderr, controlPlaneToken) {
			t.Fatalf("%v: stderr %s", args, o.stderr)
		}
	}
	if r := s.received()[0]; r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("Authorization %q", r.Auth)
	}
	// Without it, nothing is said.
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	if o := h.run("list-maps"); o.stderr != "" {
		t.Fatalf("stderr %s", o.stderr)
	}
}

func TestHelp(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}, {"--pretty"}} {
		o := h.run(args...)
		if o.code != exitOK || !strings.Contains(o.stdout, "create-map") || !strings.Contains(o.stdout, "Exit statuses") ||
			!strings.Contains(o.stdout, "0.9.0 is its last release") || !strings.Contains(o.stdout, "SNAPHOP_TOKEN") {
			t.Fatalf("%v: exit %d, %s", args, o.code, o.stdout)
		}
	}
	for _, cmd := range commands() {
		for _, args := range [][]string{{"help", cmd.Name}, {cmd.Name, "--help"}} {
			o := h.run(args...)
			if o.code != exitOK || !strings.Contains(o.stdout, "snaphop-maps "+cmd.Name) || !strings.Contains(o.stdout, cmd.Example) {
				t.Fatalf("%v: exit %d, %s", args, o.code, o.stdout)
			}
			if cmd.Tool != "" && !strings.Contains(o.stdout, "MCP tool: "+cmd.Tool) {
				t.Fatalf("%v does not name its tool: %s", args, o.stdout)
			}
		}
	}
	if o := h.run("help", "get-map"); !strings.Contains(o.stdout, "--id string (required)") || !strings.Contains(o.stdout, "[ID]") {
		t.Fatalf("help get-map = %s", o.stdout)
	}
}

func TestSchemaDescribesEveryCommand(t *testing.T) {
	t.Parallel()
	out := newHarness(t, nil).run("schema").success(t)
	if out["name"] != "snaphop-maps" || out["version"] != "1.2.3" || out["defaultUrl"] != DefaultURL || out["dashboardUrl"] != DashboardURL {
		t.Fatalf("schema = %v", out)
	}
	if deprecated := out["deprecated"].(map[string]any); deprecated["successor"] != Successor || deprecated["command"] != "snaphop maps" ||
		deprecated["message"] != deprecation.Message {
		t.Fatalf("deprecated = %v", deprecated)
	}
	listed := out["commands"].([]any)
	if len(listed) != len(commands()) {
		t.Fatalf("schema lists %d commands, want %d", len(listed), len(commands()))
	}
	var create map[string]any
	for _, entry := range listed {
		if entry.(map[string]any)["name"] == "create-map" {
			create = entry.(map[string]any)
		}
	}
	if create["tool"] != "create_map" || create["needsApiKey"] != true {
		t.Fatalf("create-map = %v", create)
	}
	if len(out["exitStatuses"].([]any)) != 8 || len(out["environment"].([]any)) != 2 || len(out["globalFlags"].([]any)) != 4 {
		t.Fatalf("schema = %v", out)
	}
	for _, entry := range listed {
		cmd := entry.(map[string]any)
		if _, isList := cmd["flags"].([]any); !isList {
			t.Errorf("%s's flags are %v, not a list", cmd["name"], cmd["flags"])
		}
		// A command that writes files or sends a token says so.
		if name := cmd["name"]; (name == "skill" && cmd["readOnly"] != false) || (name == "call" && cmd["needsApiKey"] != true) {
			t.Errorf("%s = %v", name, cmd)
		}
	}
}

// TestTheRemovedCommandsAreGone is Stack ADR 0022, decision 2: the eight commands whose tools moved to
// dash, and the SnapHop Maps API key's flag and variables, are no longer offered.
func TestTheRemovedCommandsAreGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t, newService(t, never(t)))
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	for _, name := range []string{"register-agent", "get-account", "invite-person", "list-invitations", "revoke-invitation",
		"list-members", "remove-member", "replace-key"} {
		h.run(name).failure(t, exitUsage, "UNKNOWN_COMMAND")
		h.run(strings.ReplaceAll(name, "-", "_")).failure(t, exitUsage, "UNKNOWN_COMMAND")
	}
	h.run("list-maps", "--credentials", "credentials.json").failure(t, exitUsage, "INVALID_FLAG")
	h.run("--credentials", "credentials.json", "list-maps").failure(t, exitUsage, "INVALID_FLAG")
	schema := h.run("schema").stdout
	for _, gone := range []string{"SNAPHOP_MAPS_API_KEY", "SNAPHOP_MAPS_CREDENTIALS", "legacyOnly", "register", "no-save", "overwrite"} {
		if strings.Contains(schema, gone) {
			t.Errorf("the schema still names %s", gone)
		}
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()
	out := newHarness(t, nil).run("version").success(t)
	if out["version"] != "1.2.3" || out["protocolVersion"] != "2025-06-18" {
		t.Fatalf("version = %v", out)
	}
}

func TestAnAnswerThatCannotBePrintedIsReported(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args []string
		hint string
	}{
		{[]string{"create-map", "--name", "N"}, "list-maps"},
		{[]string{"get-map", "m1"}, "safe to repeat"},
		{[]string{"ping"}, "Run it again"},
		{[]string{"version"}, "Run it again"},
		{[]string{"help"}, "Run it again"},
		{nil, "Run it again"},
		{[]string{"get-map", "--help"}, "Run it again"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, newService(t, func(request) answer { return tool(map[string]any{"id": "m1"}) }))
			h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
			h.stdout = failingWriter{}
			if p := h.run(tc.args...).failure(t, exitUnwritten, "OUTPUT_FAILED"); !strings.Contains(p.Hint, tc.hint) {
				t.Fatalf("hint = %q, want %q", p.Hint, tc.hint)
			}
		})
	}
}

func TestRelativePathsAreReadAgainstTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	out := h.run("skill", "install", "--client", "claude", "--project", "project").success(t)
	if out["path"] != filepath.Join(h.dir, "project", ".claude", "skills", "snaphop-maps") {
		t.Fatalf("install = %v", out)
	}
}
