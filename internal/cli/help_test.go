package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestHelp(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}, {"--pretty"}} {
		o := h.run(args...)
		for _, want := range []string{"snaphop maps create-map", "Exit statuses", "SNAPHOP_TOKEN_COMMAND", "8  Proposed", "jobrobot", "sign"} {
			if o.code != exitOK || !strings.Contains(o.stdout, want) {
				t.Fatalf("%v: exit %d, lacks %q: %s", args, o.code, want, o.stdout)
			}
		}
	}
	for _, p := range products {
		for _, args := range [][]string{{"help", p.Slug}, {p.Slug}, {p.Slug, "--help"}} {
			if o := h.run(args...); o.code != exitOK || !strings.Contains(o.stdout, "Usage: snaphop "+p.Slug+" COMMAND") {
				t.Fatalf("%v: exit %d, %s", args, o.code, o.stdout)
			}
		}
		for _, cmd := range p.commands() {
			for _, args := range [][]string{{"help", p.Slug, cmd.Name}, {p.Slug, cmd.Name, "--help"}} {
				o := h.run(args...)
				if o.code != exitOK || !strings.Contains(o.stdout, "snaphop "+p.Slug+" "+cmd.Name) || !strings.Contains(o.stdout, cmd.Example) {
					t.Fatalf("%v: exit %d, %s", args, o.code, o.stdout)
				}
				if cmd.Tool != "" && !strings.Contains(o.stdout, "MCP tool: "+cmd.Tool) {
					t.Fatalf("%v does not name its tool: %s", args, o.stdout)
				}
			}
		}
	}
	for _, cmd := range localCommands() {
		if o := h.run("help", cmd.Name); o.code != exitOK || !strings.Contains(o.stdout, "Usage: snaphop "+cmd.Name) {
			t.Fatalf("help %s: %s", cmd.Name, o.stdout)
		}
	}
	if o := h.run("help", "jobrobot"); !strings.Contains(o.stdout, "no commands for its tools yet") {
		t.Fatalf("help jobrobot = %s", o.stdout)
	}
	o := h.run("help", "maps", "withdraw-map")
	if !strings.Contains(o.stdout, "--id string (required)") || !strings.Contains(o.stdout, "[ID]") || !strings.Contains(o.stdout, "needs --yes") {
		t.Fatalf("help maps withdraw-map = %s", o.stdout)
	}
	if o := h.run("help", "maps", "create-map"); !strings.Contains(o.stdout, "--markers json") || !strings.Contains(o.stdout, "JSON Schema: {") {
		t.Fatalf("help maps create-map = %s", o.stdout)
	}
	h.run("help", "maps", "x", "y").failure(t, exitUsage, "UNEXPECTED_ARGUMENT")
	h.run("help", "products", "x").failure(t, exitUsage, "UNKNOWN_COMMAND")
}

func TestSchemaDescribesEveryProductAndCommand(t *testing.T) {
	t.Parallel()
	out := newHarness(t, nil).run("schema").success(t)
	if out["name"] != "snaphop" || out["version"] != "1.2.3" || out["mcpUrl"] != DefaultMCPURL || out["apiUrl"] != DefaultAPIURL || out["dashboardUrl"] != DashboardURL {
		t.Fatalf("schema = %v", out)
	}
	described := out["products"].([]any)
	if len(described) != len(products) {
		t.Fatalf("%d products", len(described))
	}
	for i, entry := range described {
		p := entry.(map[string]any)
		if p["product"] != products[i].Slug || len(p["commands"].([]any)) != len(products[i].commands()) || p["mcpUrl"] != DefaultMCPURL+"/"+products[i].Slug {
			t.Fatalf("product %v", p)
		}
		if file, _ := p["toolFile"].(map[string]any); (file != nil) != (products[i].tools != nil) {
			t.Fatalf("toolFile %v", p["toolFile"])
		}
	}
	if len(out["exitStatuses"].([]any)) != 9 || len(out["environment"].([]any)) != 6 || len(out["globalFlags"].([]any)) != 4 ||
		len(out["commands"].([]any)) != len(localCommands()) {
		t.Fatalf("schema = %v", out)
	}
	for _, entry := range out["commands"].([]any) {
		if _, isList := entry.(map[string]any)["flags"].([]any); !isList {
			t.Errorf("%v's flags are not a list", entry)
		}
	}
	// A generated flag keeps the tool's JSON Schema.
	var create map[string]any
	for _, entry := range described[0].(map[string]any)["commands"].([]any) {
		if entry.(map[string]any)["name"] == "create-map" {
			create = entry.(map[string]any)
		}
	}
	if create["tool"] != "create_map" || !strings.Contains(mustJSON(create["flags"]), `"schema":{`) {
		t.Fatalf("create-map = %v", create)
	}
}

func mustJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func TestVersion(t *testing.T) {
	t.Parallel()
	out := newHarness(t, nil).run("version").success(t)
	files := out["toolFiles"].([]any)
	maps := files[0].(map[string]any)
	if out["version"] != "1.2.3" || out["protocolVersion"] != "2025-06-18" || len(files) != 1 || maps["product"] != "maps" ||
		maps["commit"] != mapsProduct().tools.Commit || maps["sha256"] != mapsProduct().tools.SHA256 || maps["tools"] != 10.0 {
		t.Fatalf("version = %v", out)
	}
}

func TestProducts(t *testing.T) {
	t.Parallel()
	out := newHarness(t, nil).run("products").success(t)
	listed := out["products"].([]any)
	if len(listed) != 3 {
		t.Fatalf("products = %v", out)
	}
	for i, slug := range []string{"maps", "jobrobot", "sign"} {
		p := listed[i].(map[string]any)
		if p["product"] != slug || p["mcpUrl"] != DefaultMCPURL+"/"+slug || (slug == "maps") != (p["tools"] != nil) || (slug == "maps") != (p["commit"] != nil) {
			t.Fatalf("product %v", p)
		}
	}
}

// TestTheRemovedCommandsAreGone: the commands whose tools moved to dash, and the flags and variables of
// SnapHop Maps API keys, are offered nowhere.
func TestTheRemovedCommandsAreGone(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, never(t))
	for _, name := range []string{"register-agent", "get-account", "invite-person", "list-members", "replace-key", "credentials"} {
		h.maps(name).failure(t, exitUsage, "UNKNOWN_COMMAND")
	}
	h.maps("list-maps", "--api-key", otherToken).failure(t, exitUsage, "INVALID_FLAG")
	schema := h.run("schema").stdout
	for _, gone := range []string{"SNAPHOP_MAPS_API_KEY", "SNAPHOP_MAPS_CREDENTIALS", "api-key", "register-agent", "--print"} {
		if strings.Contains(schema, gone) {
			t.Errorf("the schema still names %s", gone)
		}
	}
}

// TestANumberArgument: a tool argument of JSON Schema type number is sent as the number given.
func TestANumberArgument(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"ok": true}) })
	inv := &invocation{env: defaults(h.env(nil, nil, nil)), product: mapsProduct(), cmd: &command{Name: "zoom", Tool: "zoom",
		Flags: []flagSpec{{Name: "level", Argument: "level", Kind: kindNumber}}}}
	var stderr strings.Builder
	inv.env.Stderr = &stderr
	if code, ok := inv.parse([]string{"--level", "2.5"}); !ok {
		t.Fatalf("parse %d", code)
	}
	arguments, _, ok := inv.arguments()
	if !ok || arguments["level"] != json.Number("2.5") {
		t.Fatalf("arguments %v", arguments)
	}
	for _, bad := range []string{"two", "NaN", "0x1"} {
		inv.positional = nil
		inv.parse([]string{"--level", bad})
		if _, code, ok := inv.arguments(); ok || code != exitUsage {
			t.Fatalf("%s: arguments ok", bad)
		}
	}
	if len(s.received()) != 0 || !strings.Contains(stderr.String(), "not a number") {
		t.Fatalf("stderr %s", stderr.String())
	}
}

func TestSecurityLine(t *testing.T) {
	t.Parallel()
	if line, err := securityLine("add-generic-password", "-a", "ws_1@https://mcp.snaphop.ai"); err != nil || line != `"add-generic-password" "-a" "ws_1@https://mcp.snaphop.ai"`+"\n" {
		t.Fatalf("line %q, %v", line, err)
	}
	for _, word := range []string{`a"b`, `a\b`, "a\nb", "a\rb"} {
		if _, err := securityLine("x", word); err == nil {
			t.Errorf("%q was quoted", word)
		}
	}
	// A token that could hold such a character is never stored that way: login refuses it first, and
	// the macOS keychain refuses the line.
	chain := newFakeKeychain()
	k := macKeychain{run: func(ctx context.Context, argv []string, stdin []byte) ([]byte, error) {
		return chain.run(ctx, argv, stdin, 0)
	}}
	if err := k.store(context.Background(), "ws_1", `bad"secret`); err == nil || len(chain.argv) != 0 {
		t.Fatal("stored")
	}
}
