package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/snaphop/snaphop-cli/internal/catalog"
)

// mapsHarness is a harness whose $SNAPHOP_TOKEN is for a fake SnapHop Maps plane, as snaphop-maps 0.9.0
// reached one through $SNAPHOP_MAPS_URL.
func mapsHarness(t *testing.T, respond func(request) answer) (*service, *harness) {
	t.Helper()
	s := newService(t, respond)
	h := newHarness(t, s)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	return s, h
}

// TestEveryToolIsACommand holds each product's commands to its copied tool file: every tool is a
// command named for it, every argument a flag of the type it is, required as the tool requires it, and
// its hints as the tool states them, explicitly.
func TestEveryToolIsACommand(t *testing.T) {
	t.Parallel()
	for _, copied := range catalog.Products() {
		p := findProduct(copied.Slug)
		if p == nil || p.tools == nil || p.tools.SHA256 != copied.SHA256 {
			t.Fatalf("the tool file of %s is not this build's", copied.Slug)
		}
		for _, tool := range copied.Tools {
			cmd := p.lookup(tool.Name)
			if cmd == nil || cmd.Name != strings.ReplaceAll(tool.Name, "_", "-") || cmd.Tool != tool.Name {
				t.Errorf("%s has no command for %s", p.Slug, tool.Name)
				continue
			}
			if cmd.ReadOnly != tool.ReadOnly || cmd.Destructive != tool.Destructive {
				t.Errorf("%s is read-only %v and destructive %v; the tool says %v and %v", cmd.Name, cmd.ReadOnly, cmd.Destructive, tool.ReadOnly, tool.Destructive)
			}
			sent := map[string]flagSpec{}
			for _, spec := range cmd.Flags {
				if spec.Argument != "" {
					sent[spec.Argument] = spec
				}
			}
			if len(sent) != len(tool.Arguments) {
				t.Errorf("%s sends %d arguments; %s takes %d", cmd.Name, len(sent), tool.Name, len(tool.Arguments))
			}
			for _, argument := range tool.Arguments {
				spec, ok := sent[argument.Name]
				if !ok || spec.Required != argument.Required || string(spec.Kind) != argument.Type || spec.Name != argument.Flag {
					t.Errorf("%s's flag for %s is %+v; the tool's argument is %+v", cmd.Name, argument.Name, spec, argument)
				}
			}
			if cmd.Destructive != slices.ContainsFunc(cmd.Flags, func(spec flagSpec) bool { return spec.Name == "yes" }) {
				t.Errorf("%s takes --yes only if it is destructive", cmd.Name)
			}
		}
	}
}

// TestEveryOverlayNamesWhatTheToolFileHas: what a product's overlay says of a tool is said of one its
// tool file has, and a positional is one of that tool's arguments.
func TestEveryOverlayNamesWhatTheToolFileHas(t *testing.T) {
	t.Parallel()
	for _, p := range products {
		for name, extra := range p.overlay.tools {
			tool, ok := p.tool(name)
			if !ok {
				t.Errorf("%s's overlay names %s, which its tool file does not have", p.Slug, name)
				continue
			}
			if extra.positional != "" && !slices.ContainsFunc(tool.Arguments, func(a catalog.Argument) bool { return a.Name == extra.positional }) {
				t.Errorf("%s's positional %s is not an argument of %s", p.Slug, extra.positional, name)
			}
			if !strings.HasPrefix(extra.example, "snaphop "+p.Slug+" "+tool.Command) {
				t.Errorf("%s's example %q is not of `snaphop %s %s`", name, extra.example, p.Slug, tool.Command)
			}
		}
	}
	// Maps' overlay covers every tool of its own, so nothing new comes without its example.
	maps := mapsProduct()
	if len(maps.overlay.tools) != len(maps.tools.Tools) {
		t.Errorf("the Maps overlay has %d tools, its tool file %d", len(maps.overlay.tools), len(maps.tools.Tools))
	}
}

// TestNoToolTakesAReservedName: a generated command never hides call, tools, guide or ping, and no
// argument's flag is a global one.
func TestNoToolTakesAReservedName(t *testing.T) {
	t.Parallel()
	reserved := map[string]bool{}
	for _, cmd := range mapsProduct().commands()[len(mapsProduct().tools.Tools):] {
		reserved[cmd.Name] = true
	}
	reserved["help"] = true
	if len(reserved) != len(catalog.ReservedCommands) {
		t.Fatalf("reserved commands %v, the generator's %v", reserved, catalog.ReservedCommands)
	}
	for _, name := range catalog.ReservedCommands {
		if !reserved[name] {
			t.Errorf("the generator reserves %s, which is no command of every product", name)
		}
	}
	flags := []string{"help"}
	for _, spec := range append(append([]flagSpec{}, globalFlags...), argsFlag, yesFlag) {
		flags = append(flags, spec.Name)
	}
	slices.Sort(flags)
	if !slices.Equal(flags, catalog.ReservedFlags) {
		t.Errorf("reserved flags %v, the generator's %v", flags, catalog.ReservedFlags)
	}
}

// TestCommandsCallTheirTools runs each tool's command and checks the one request it sends.
func TestCommandsCallTheirTools(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		args      []string
		tool      string
		arguments string
	}{
		{"create", []string{"create-map", "--name", "Coffee", "--style", "positron",
			"--markers", `[{"position": [-9.1427, 38.7107], "title": "A Brasileira"}]`,
			"--view", `{"center": [-9.1427, 38.7107], "zoom": 15}`,
			"--controls", `{"scale": false}`, "--publish=false"},
			"create_map", `{"controls":{"scale":false},"markers":[{"position":[-9.1427,38.7107],"title":"A Brasileira"}],"name":"Coffee","publish":false,"style":"positron","view":{"center":[-9.1427,38.7107],"zoom":15}}`},
		{"create keeps the service's default", []string{"create-map", "--name", "Coffee"}, "create_map", `{"name":"Coffee"}`},
		{"list", []string{"list-maps"}, "list_maps", `{}`},
		{"list a page", []string{"list-maps", "--limit", "20", "--cursor", "bWFwczpu"}, "list_maps", `{"cursor":"bWFwczpu","limit":20}`},
		{"get by position", []string{"get-map", "m1"}, "get_map", `{"id":"m1"}`},
		{"get by flag", []string{"get-map", "--id", "m1"}, "get_map", `{"id":"m1"}`},
		{"flags after the id", []string{"get-map", "m1", "--pretty"}, "get_map", `{"id":"m1"}`},
		{"update", []string{"update-map", "m1", "--args", `{"name": "Old", "style": "dark"}`, "--name", "New", "--view", "null", "--publish"},
			"update_map", `{"id":"m1","name":"New","publish":true,"style":"dark","view":null}`},
		{"publish", []string{"publish-map", "m1"}, "publish_map", `{"id":"m1"}`},
		{"installation", []string{"get-installation"}, "get_installation", `{}`},
		{"releases", []string{"list-releases", "m1"}, "list_releases", `{"id":"m1"}`},
		{"activity page", []string{"list-activity", "--limit", "5", "--cursor", "YWN0aXZpdHk6"}, "list_activity", `{"cursor":"YWN0aXZpdHk6","limit":5}`},
		{"rollback", []string{"rollback-map", "m1", "--release", "2"}, "rollback_map", `{"id":"m1","release":2}`},
		{"rollback expecting a release", []string{"rollback-map", "--id", "m1", "--release", "1", "--expected-active", "3"},
			"rollback_map", `{"expectedActive":3,"id":"m1","release":1}`},
		{"withdraw", []string{"withdraw-map", "m1", "--yes"}, "withdraw_map", `{"id":"m1"}`},
		{"call", []string{"call", "get-map", "--args", `{"id": "m1"}`}, "get_map", `{"id":"m1"}`},
		{"a tool's own name", []string{"list_maps"}, "list_maps", `{}`},
		{"global flags first", []string{"--pretty", "--timeout", "5s", "list-maps"}, "list_maps", `{}`},
		{"numbers kept exactly", []string{"call", "get_map", "--args", `{"id": "m1", "n": 12345678901234567890}`}, "get_map", `{"id":"m1","n":12345678901234567890}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"ok": true}) })
			o := h.maps(tc.args...)
			if got := o.success(t); got["ok"] != true || o.stderr != "" {
				t.Fatalf("stdout %s, stderr %s", o.stdout, o.stderr)
			}
			r := s.only()
			if r.Method != "tools/call" || r.Tool != tc.tool || r.Raw != tc.arguments || r.Auth != "Bearer "+controlPlaneToken {
				t.Fatalf("sent %s %s %s with %q, want %s %s", r.Method, r.Tool, r.Raw, r.Auth, tc.tool, tc.arguments)
			}
		})
	}
}

// TestGlobalFlagsComeBeforeTheProduct too.
func TestGlobalFlagsComeBeforeTheProduct(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	h.run("--pretty", "maps", "--timeout=5s", "list-maps").success(t)
	if r := s.only(); r.Tool != "list_maps" {
		t.Fatalf("sent %+v", r)
	}
	h.run("--frobnicate", "maps", "list-maps").failure(t, exitUsage, "INVALID_FLAG")
	if p := h.run("maps", "--frobnicate", "list-maps").failure(t, exitUsage, "INVALID_FLAG"); !strings.Contains(p.Hint, "snaphop maps COMMAND") {
		t.Fatalf("error %+v", p)
	}
}

func TestOutputIsOneLineOrIndented(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	if o := h.maps("list-maps"); o.stdout != "{\"maps\":[]}\n" {
		t.Fatalf("stdout = %q", o.stdout)
	}
	if o := h.maps("list-maps", "--pretty"); o.stdout != "{\n  \"maps\": []\n}\n" {
		t.Fatalf("stdout = %q", o.stdout)
	}
}

func TestJSONArgumentsFromFilesAndStandardInput(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"id": "m1"}) })
	h.stdin = strings.NewReader(`[{"position": [1, 2], "title": "From stdin"}]`)
	path := h.file("view.json", `{"center": [1, 2], "zoom": 3}`)
	h.maps("create-map", "--name", "N", "--markers", "-", "--view", "@"+path).success(t)
	sent, _ := json.Marshal(s.only().Arguments)
	if string(sent) != `{"markers":[{"position":[1,2],"title":"From stdin"}],"name":"N","view":{"center":[1,2],"zoom":3}}` {
		t.Fatalf("sent %s", sent)
	}
}

// TestFilesAndStandardInputAreArguments: a file given after @, or as standard input, is read.
func TestFilesAndStandardInputAreArguments(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	file, err := os.Open(h.file("args.json", `{"limit": 2}`))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	h.stdin = file
	h.maps("list-maps", "--args", "-").success(t)
	h.maps("list-maps", "--args", "@args.json").success(t)
	for _, r := range s.received() {
		if r.Arguments["limit"] != 2.0 {
			t.Fatalf("requests = %+v", s.received())
		}
	}
}

func TestLocalRefusalsSendNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		args  []string
		exit  int
		code  string
		stdin io.Reader
	}{
		{"unknown command", []string{"frobnicate"}, exitUsage, "UNKNOWN_COMMAND", nil},
		{"unknown product command", []string{"maps", "frobnicate"}, exitUsage, "UNKNOWN_COMMAND", nil},
		{"unknown flag", []string{"maps", "list-maps", "--frobnicate"}, exitUsage, "INVALID_FLAG", nil},
		{"argument to a command without one", []string{"maps", "list-maps", "extra"}, exitUsage, "UNEXPECTED_ARGUMENT", nil},
		{"two ids", []string{"maps", "get-map", "m1", "m2"}, exitUsage, "UNEXPECTED_ARGUMENT", nil},
		{"missing id", []string{"maps", "get-map"}, exitUsage, "MISSING_ARGUMENT", nil},
		{"missing name", []string{"maps", "create-map"}, exitUsage, "MISSING_ARGUMENT", nil},
		{"missing tool", []string{"maps", "call"}, exitUsage, "MISSING_ARGUMENT", nil},
		{"args not an object", []string{"maps", "call", "list_maps", "--args", "[1]"}, exitUsage, "INVALID_JSON", nil},
		{"args not json", []string{"maps", "list-maps", "--args", "{"}, exitUsage, "INVALID_JSON", nil},
		{"two json values", []string{"maps", "create-map", "--name", "N", "--markers", "[] []"}, exitUsage, "INVALID_JSON", nil},
		{"markers not json", []string{"maps", "create-map", "--name", "N", "--markers", "[{"}, exitUsage, "INVALID_JSON", nil},
		{"missing file", []string{"maps", "create-map", "--name", "N", "--markers", "@/no/such/file.json"}, exitUsage, "INPUT_UNREADABLE", nil},
		{"file is a directory", []string{"maps", "create-map", "--name", "N", "--markers", "@."}, exitUsage, "INPUT_UNREADABLE", nil},
		{"stdin too large", []string{"maps", "create-map", "--name", "N", "--markers", "-"}, exitUsage, "INPUT_TOO_LARGE", strings.NewReader(strings.Repeat(" ", maxInputBytes+1))},
		{"stdin twice", []string{"maps", "create-map", "--name", "N", "--markers", "-", "--view", "-"}, exitUsage, "INVALID_FLAG", strings.NewReader("[]")},
		{"stdin unreadable", []string{"maps", "create-map", "--name", "N", "--markers", "-"}, exitFailure, "INPUT_UNREADABLE", failingReader{}},
		{"withdraw unconfirmed", []string{"maps", "withdraw-map", "m1"}, exitUsage, "CONFIRMATION_REQUIRED", nil},
		{"release not a number", []string{"maps", "rollback-map", "m1", "--release", "two"}, exitUsage, "INVALID_FLAG", nil},
		{"limit not a number", []string{"maps", "list-maps", "--limit", "ten"}, exitUsage, "INVALID_FLAG", nil},
		{"release missing", []string{"maps", "rollback-map", "m1"}, exitUsage, "MISSING_ARGUMENT", nil},
		{"withdraw unconfirmed by call", []string{"maps", "call", "withdraw_map", "--args", `{"id": "m1"}`}, exitUsage, "CONFIRMATION_REQUIRED", nil},
		{"an apiKey argument", []string{"maps", "call", "list_maps", "--args", `{"apiKey": "sh_agent_x"}`}, exitUsage, "API_KEY_ARGUMENT", nil},
		{"Maps own host", []string{"maps", "list-maps", "--url", "https://maps.snaphop.ai"}, exitUsage, "INVALID_URL", nil},
		{"not a url", []string{"maps", "list-maps", "--url", "http://[::1"}, exitUsage, "INVALID_URL", nil},
		{"no host", []string{"maps", "list-maps", "--url", "https://"}, exitUsage, "INVALID_URL", nil},
		{"not http", []string{"maps", "list-maps", "--url", "ftp://mcp.snaphop.ai"}, exitUsage, "INVALID_URL", nil},
		{"credentials in url", []string{"maps", "list-maps", "--url", "https://user:pw@mcp.snaphop.ai"}, exitUsage, "INVALID_URL", nil},
		{"query in url", []string{"maps", "list-maps", "--url", "https://mcp.snaphop.ai/?x=1"}, exitUsage, "INVALID_URL", nil},
		{"fragment in url", []string{"maps", "list-maps", "--url", "https://mcp.snaphop.ai/#x"}, exitUsage, "INVALID_URL", nil},
		{"plain http elsewhere", []string{"maps", "list-maps", "--url", "http://mcp.snaphop.ai"}, exitUsage, "INVALID_URL", nil},
		{"bad timeout", []string{"maps", "list-maps", "--timeout", "soon"}, exitUsage, "INVALID_FLAG", nil},
		{"negative timeout", []string{"maps", "list-maps", "--timeout", "-1s"}, exitUsage, "INVALID_FLAG", nil},
		{"help for nothing", []string{"help", "frobnicate"}, exitUsage, "UNKNOWN_COMMAND", nil},
		{"help for a product's nothing", []string{"help", "maps", "frobnicate"}, exitUsage, "UNKNOWN_COMMAND", nil},
		{"a switch's value", []string{"maps", "update-map", "--id", "m1", "--publish", "false"}, exitUsage, "INVALID_FLAG", nil},
		{"the id twice", []string{"maps", "withdraw-map", "--id", "keep-me", "--yes", "other"}, exitUsage, "CONFLICTING_ARGUMENT", nil},
		{"a stray bracket", []string{"maps", "create-map", "--name", "N", "--markers", `[{"position": [1, 2]}]]`}, exitUsage, "INVALID_JSON", nil},
		{"apiKey null", []string{"maps", "list-maps", "--args", `{"apiKey": null}`}, exitUsage, "API_KEY_ARGUMENT", nil},
		{"a command flag before the command", []string{"--name", "N", "maps", "create-map"}, exitUsage, "INVALID_FLAG", nil},
		{"a mistyped flag and no command", []string{"--verison"}, exitUsage, "INVALID_FLAG", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, never(t))
			if tc.stdin != nil {
				h.stdin = tc.stdin
			}
			p := h.run(tc.args...).failure(t, tc.exit, tc.code)
			if p.Message == "" || p.Hint == "" {
				t.Fatalf("error without message or hint: %+v", p)
			}
		})
	}
}

// TestABadAddressHidesItsSecrets: an address refused for credentials or a query is not quoted back,
// since what it carries may be a password or a key; one without them is, so its mistake can be seen.
func TestABadAddressHidesItsSecrets(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"https://u:pw-secret@x/maps", "https://x/maps?key=pw-secret", "https://x/maps#pw-secret", "http://u:pw-secret@[::1", "ftp://u:pw-secret@x", "http://pw-secret@example.com"} {
		_, h := mapsHarness(t, never(t))
		o := h.maps("list-maps", "--url", raw)
		if p := o.failure(t, exitUsage, "INVALID_URL"); strings.Contains(o.stdout+o.stderr, "pw-secret") || !strings.HasPrefix(p.Message, "--url is") {
			t.Fatalf("%s: %s", raw, o.stderr)
		}
	}
	_, h := mapsHarness(t, never(t))
	if p := h.maps("list-maps", "--url", "ftp://x").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, `"ftp://x"`) {
		t.Fatalf("message %q", p.Message)
	}
}

// TestAHostOutsideASCIIIsRefused: a host that Go's resolver would fold into a SnapHop host, with a
// fullwidth letter or another script's dot, is refused wherever an address is given, so that no check
// of the host by name is bypassed, and an agent session never reaches the control plane that way.
func TestAHostOutsideASCIIIsRefused(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"https://mcp.snaphop.\uff41\uff49", "https://mcp.snaphop.ai\u3002", "https://mcp\uff0esnaphop.ai", "https://mcp.snaphop\uff61ai",
		"https://mcp.snaphop.%EF%BD%81i", "https://[fe80::1%25en0]", "https://[fe80::1%25en0]:8443/maps"} {
		_, h := mapsHarness(t, never(t))
		if p := h.maps("list-maps", "--url", raw).failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "outside ASCII") {
			t.Fatalf("%s: %+v", raw, p)
		}
		if p := h.maps("list-maps", "--url", raw+"/maps").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "outside ASCII") {
			t.Fatalf("%s: %+v", raw, p)
		}
		h = newHarness(t, nil)
		h.vars["SNAPHOP_AGENT_SESSION"], h.vars["SNAPHOP_MCP_URL"] = "ses_abcdefgh", raw
		h.maps("list-maps").failure(t, exitUsage, "INVALID_URL")
	}
}

// TestAnUnparsableAddressIsSnapHops: snapHopHost, given what serviceURL never gives, refuses it.
func TestAnUnparsableAddressIsSnapHops(t *testing.T) {
	t.Parallel()
	if !snapHopHost("https://[fe80::1%en0]") || snapHopHost("https://proxy.example") {
		t.Fatal("snapHopHost")
	}
}

func TestServiceAddresses(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"HTTPS://MCP.SnapHop.AI/":     "https://mcp.snaphop.ai",
		"https://mcp.snaphop.ai/maps": "https://mcp.snaphop.ai/maps",
		"https://example.com/maps/":   "https://example.com/maps",
		"http://localhost:8080":       "http://localhost:8080",
		"http://LOCALHOST:8080":       "http://localhost:8080",
		"http://127.0.0.1:8080/":      "http://127.0.0.1:8080",
		"http://[::1]:8080":           "http://[::1]:8080",
		"https://mcp.snaphop.ai:443":  "https://mcp.snaphop.ai",
		"http://[::1]:80":             "http://[::1]",
		"https://example.com:8443":    "https://example.com:8443",
		"http://localhost:443":        "http://localhost:443",
	}
	for raw, want := range cases {
		if got, err := serviceURL(raw, "--url"); err != nil || got != want {
			t.Errorf("serviceURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

// TestAnAddressNamesTheProductsServer: one with a path is the server; a bare one is a control plane's
// MCP host, or for maps a Maps plane, whose server is at /mcp.
func TestAnAddressNamesTheProductsServer(t *testing.T) {
	t.Parallel()
	cases := []struct{ product, raw, want string }{
		{"maps", "https://mcp.snaphop.ai/maps", "https://mcp.snaphop.ai/maps"},
		{"maps", "http://localhost:8084", "http://localhost:8084/mcp"},
		{"maps", "http://localhost:8084/mcp/", "http://localhost:8084/mcp"},
		{"sign", "http://localhost:8090", "http://localhost:8090/sign"},
		{"jobrobot", "https://example.com/jr", "https://example.com/jr"},
	}
	for _, tc := range cases {
		inv := &invocation{product: findProduct(tc.product)}
		if got, problem := inv.address(tc.raw, "--url"); problem != nil || got != tc.want {
			t.Errorf("%s at %q = %q, %v; want %q", tc.product, tc.raw, got, problem, tc.want)
		}
	}
}

// TestTheServiceRefusal: a refusal reaches standard error as the service gave it, every field
// included, with this program's next step for its code, or else the service's own.
func TestTheServiceRefusal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		answer answer
		code   string
		hint   string
		stderr string
	}{
		{"known code", refusal(map[string]any{"error": map[string]any{"code": "MAP_INVALID", "message": "The map is invalid", "hint": "the service's",
			"fields": map[string]any{"markers[0].position": "is [longitude, latitude]"}}}), "MAP_INVALID", "[longitude, latitude]", `"markers[0].position"`},
		{"unknown code", refusal(map[string]any{"error": map[string]any{"code": "SOMETHING_NEW", "message": "New"}}), "SOMETHING_NEW", "", `"message":"New"`},
		{"unknown code with the service's hint", refusal(map[string]any{"error": map[string]any{"code": "SOMETHING_NEW", "message": "New", "hint": "Do Y", "limit": 5}}),
			"SOMETHING_NEW", "Do Y", `"limit":5`},
		{"a code that is not a string", refusal(map[string]any{"error": map[string]any{"code": 5}}), "REFUSED", "", `"detail":{"error":{"code":5}}`},
		{"no error object", refusal(map[string]any{"why": "unknown"}), "REFUSED", "", `"detail":{"why":"unknown"}`},
		{"words alone", result(map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "Bad id"}}}), "REFUSED", "", `"detail":"Bad id"`},
		{"invalid arguments", refusal(map[string]any{"error": map[string]any{"code": "INVALID_ARGUMENTS", "message": "No"}}), "INVALID_ARGUMENTS", "snaphop maps tools", ""},
		{"only a person", refusal(map[string]any{"error": map[string]any{"code": "PERSON_REQUIRED", "message": "Only a person may"}}), "PERSON_REQUIRED", DashboardURL, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return tc.answer })
			o := h.maps("create-map", "--name", "N")
			p := o.failure(t, exitRefused, tc.code)
			if (p.Hint == "") != (tc.hint == "") || !strings.Contains(p.Hint, tc.hint) {
				t.Fatalf("hint = %q, want %q", p.Hint, tc.hint)
			}
			if o.stdout != "" || !strings.Contains(o.stderr, tc.stderr) {
				t.Fatalf("stdout = %q, stderr = %s, want %s", o.stdout, o.stderr, tc.stderr)
			}
		})
	}
}

// TestAnUnknownToolSaysWhatToDo: a tool this build has a command for, which the product no longer
// serves, means this build is out of date; one it does not know is the product's to list.
func TestAnUnknownToolSaysWhatToDo(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, func(request) answer {
		return refusal(map[string]any{"error": map[string]any{"code": "UNKNOWN_TOOL", "message": "There is no tool named that"}})
	})
	if p := h.maps("list-maps").failure(t, exitRefused, "UNKNOWN_TOOL"); !strings.Contains(p.Hint, "Update snaphop") {
		t.Fatalf("error %+v", p)
	}
	if p := h.maps("call", "list_members").failure(t, exitRefused, "UNKNOWN_TOOL"); !strings.Contains(p.Hint, DashboardURL) || strings.Contains(p.Hint, "Update") {
		t.Fatalf("error %+v", p)
	}
}

func TestARefusedPublicationKeepsTheDraft(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, func(r request) answer {
		switch r.Tool {
		case "list_maps":
			return tool(map[string]any{"maps": []any{}, "publicationError": nil})
		case "get_map":
			return tool([]any{"not an object"})
		}
		return tool(map[string]any{"id": "m1", "published": nil, "publicationError": map[string]any{"code": "TOO_MANY_REQUESTS", "message": "Slow down"}})
	})
	o := h.maps("update-map", "m1", "--name", "N")
	p := o.failure(t, exitUnpublished, "PUBLICATION_REFUSED")
	if decode(t, o.stdout)["id"] != "m1" || !strings.Contains(p.Hint, "publish-map m1") || !strings.Contains(string(p.Detail), "TOO_MANY_REQUESTS") {
		t.Fatalf("stdout %s, error %+v", o.stdout, p)
	}
	h.maps("list-maps").success(t)
	if o := h.maps("get-map", "m1"); o.code != exitOK {
		t.Fatalf("exit %d", o.code)
	}
}

func TestFailedExchangesSayWhetherToRepeat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		answer answer
		args   []string
		code   string
		known  bool
		hint   string
	}{
		{"create may have happened", answer{status: 502, body: "Bad gateway"}, []string{"create-map", "--name", "N"}, "HTTP_502", false, "list-maps"},
		{"publish may have happened", answer{status: 504}, []string{"publish-map", "m1"}, "HTTP_504", false, "unpublishedChanges"},
		{"read is safe", answer{status: 503}, []string{"get-map", "m1"}, "HTTP_503", false, "safe to repeat"},
		{"edge challenge", answer{status: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, []string{"list-maps"}, "EDGE_CHALLENGE", true, "will not help"},
		{"rate limited", answer{status: 429, header: http.Header{"Retry-After": {"30"}}}, []string{"list-maps"}, "HTTP_429", true, "after the 30"},
		{"rate limited without a time", answer{status: 429}, []string{"list-maps"}, "HTTP_429", true, "try again later."},
		{"not the service", answer{status: 404, body: "no"}, []string{"list-maps"}, "HTTP_404", true, "MCP server"},
		{"not json-rpc", answer{status: 200, body: "<html>"}, []string{"tools"}, "INVALID_RESPONSE", false, "can read"},
		{"create answered unreadably", result(map[string]any{"content": []any{map[string]any{"type": "text", "text": "Created"}}}),
			[]string{"create-map", "--name", "N"}, "INVALID_RESPONSE", false, "list-maps"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return tc.answer })
			p := h.maps(tc.args...).failure(t, exitTransport, tc.code)
			if p.OutcomeKnown == nil || *p.OutcomeKnown != tc.known || !strings.Contains(p.Hint, tc.hint) {
				t.Fatalf("error = %+v", p)
			}
		})
	}
}

func TestATimeoutIsReported(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	_, h := mapsHarness(t, func(request) answer { <-release; return answer{status: 200} })
	defer close(release)
	p := h.maps("create-map", "--name", "N", "--timeout", "50ms").failure(t, exitTransport, "TIMEOUT")
	if !strings.Contains(p.Hint, "list-maps") {
		t.Fatalf("hint = %q", p.Hint)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	t.Parallel()
	target := newService(t, never(t))
	_, h := mapsHarness(t, func(request) answer {
		return answer{status: http.StatusTemporaryRedirect, header: http.Header{"Location": {target.server.URL + "/mcp"}}}
	})
	// Run's own client is the one that must refuse redirects.
	h.http = nil
	h.maps("list-maps").failure(t, exitTransport, "HTTP_307")
}

// TestLocalhostIsDialledAtALoopbackAddress: Run's own client reaches a plane on localhost at
// 127.0.0.1 or ::1, whatever a hosts file or resolver would answer for the name.
func TestLocalhostIsDialledAtALoopbackAddress(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	h.http = nil
	h.vars["SNAPHOP_MAPS_URL"] = strings.Replace(s.server.URL, "127.0.0.1", "LocalHost", 1)
	h.maps("list-maps").success(t)
	if r := s.only(); r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("request = %+v", r)
	}
}

func TestDialLocalhost(t *testing.T) {
	t.Parallel()
	refused := errors.New("connection refused")
	cases := map[string]struct {
		address string
		refuse  map[string]bool
		dialled []string
		err     error
	}{
		"localhost":          {"localhost:8084", nil, []string{"127.0.0.1:8084"}, nil},
		"localhost on ::1":   {"LOCALHOST:8084", map[string]bool{"127.0.0.1:8084": true}, []string{"127.0.0.1:8084", "[::1]:8084"}, nil},
		"localhost nowhere":  {"localhost:8084", map[string]bool{"127.0.0.1:8084": true, "[::1]:8084": true}, []string{"127.0.0.1:8084", "[::1]:8084"}, refused},
		"another host":       {"mcp.snaphop.ai:443", nil, []string{"mcp.snaphop.ai:443"}, nil},
		"a subdomain":        {"localhost.example:80", nil, []string{"localhost.example:80"}, nil},
		"an address unsplit": {"localhost", nil, []string{"localhost"}, nil},
	}
	for name, tc := range cases {
		var dialled []string
		dial := dialLocalhost(func(_ context.Context, network, address string) (net.Conn, error) {
			dialled = append(dialled, address)
			if tc.refuse[address] {
				return nil, refused
			}
			client, server := net.Pipe()
			server.Close()
			return client, nil
		})
		conn, err := dial(context.Background(), "tcp", tc.address)
		if !reflect.DeepEqual(dialled, tc.dialled) || !errors.Is(err, tc.err) || (err == nil) != (conn != nil) {
			t.Errorf("%s: dialled %v, %v", name, dialled, err)
		}
		if conn != nil {
			conn.Close()
		}
	}
}

func TestRPCCommands(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(r request) answer {
		switch r.Method {
		case "initialize":
			return result(map[string]any{"protocolVersion": r.Params["protocolVersion"], "instructions": "SnapHop Maps publishes", "client": r.Params["clientInfo"]})
		case "tools/list":
			return result(map[string]any{"tools": []any{map[string]any{"name": "list_maps"}}})
		default:
			return result(map[string]any{})
		}
	})
	guide := h.maps("guide").success(t)
	if guide["protocolVersion"] != "2025-06-18" || guide["instructions"] != "SnapHop Maps publishes" ||
		guide["client"].(map[string]any)["version"] != "1.2.3" || guide["client"].(map[string]any)["name"] != "snaphop-cli" {
		t.Fatalf("guide = %v", guide)
	}
	if tools := h.maps("tools").success(t); len(tools["tools"].([]any)) != 1 {
		t.Fatalf("tools = %v", tools)
	}
	if ping := h.maps("ping"); ping.stdout != "{}\n" {
		t.Fatalf("ping = %+v", ping)
	}
	for _, r := range s.received() {
		if r.Auth != "Bearer "+controlPlaneToken {
			t.Fatalf("%s sent %q", r.Method, r.Auth)
		}
	}
	// Without a credential for the address they send none; a credential that is wrong stops them.
	delete(h.vars, "SNAPHOP_TOKEN")
	h.maps("ping").success(t)
	if r := s.received()[3]; r.Auth != "" {
		t.Fatalf("ping sent %q", r.Auth)
	}
	h.vars["SNAPHOP_TOKEN"] = "not a token"
	h.maps("ping").failure(t, exitUsage, "INVALID_TOKEN")
}

// TestJobRobotAndSignHaveTheirTools: a product without a copied tool file has tools, call, guide and
// ping, at its own path on the control plane.
func TestJobRobotAndSignHaveTheirTools(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"jobrobot", "sign"} {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			s := newServiceAt(t, "/"+slug, func(r request) answer {
				if r.Method == "tools/call" {
					return tool(map[string]any{"called": r.Tool})
				}
				return result(map[string]any{"tools": []any{}})
			})
			h := newHarness(t, nil).plane(s)
			h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
			h.run(slug, "tools").success(t)
			h.run(slug, "ping").success(t)
			h.run(slug, "guide").success(t)
			if out := h.run(slug, "call", "list_jobs", "--args", `{"limit": 1}`).success(t); out["called"] != "list_jobs" {
				t.Fatalf("call = %v", out)
			}
			for _, r := range s.received() {
				if r.Path != "/"+slug || r.Auth != "Bearer "+controlPlaneToken {
					t.Fatalf("request %+v", r)
				}
			}
			// An apiKey is the product's to refuse, as no flag of theirs ever took one.
			h.run(slug, "call", "x", "--args", `{"apiKey": "k"}`).success(t)
			// A call to a tool this build does not know needs no --yes, and the product decides.
			h.run(slug, "call", "delete_everything").success(t)
			// A lost answer is not called safe to repeat.
			h.stdout = failingWriter{}
			if p := h.run(slug, "call", "x").failure(t, exitUnwritten, "OUTPUT_FAILED"); !strings.Contains(p.Hint, "may have been carried out") {
				t.Fatalf("error %+v", p)
			}
		})
	}
}

func TestAFileTooLargeIsRefused(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, never(t))
	h.file("markers.json", "[]"+strings.Repeat(" ", maxInputBytes))
	if p := h.maps("create-map", "--name", "N", "--markers", "@markers.json").failure(t, exitUsage, "INPUT_TOO_LARGE"); !strings.Contains(p.Message, "markers.json") {
		t.Fatalf("error = %+v", p)
	}
}

func TestAFileIsReadFromTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"id": "m1"}) })
	h.file("markers.json", `[{"position": [1, 2], "title": "From a file"}]`)
	h.maps("create-map", "--name", "N", "--markers", "@markers.json").success(t)
	if sent, _ := json.Marshal(s.only().Arguments["markers"]); string(sent) != `[{"position":[1,2],"title":"From a file"}]` {
		t.Fatalf("sent %s", sent)
	}
}

func TestLinesThatMeanWhatTheySay(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args      []string
		arguments string
	}{
		{[]string{"get-map", "m1", "--id", "m1"}, `{"id":"m1"}`},
		{[]string{"update-map", "m1", "--publish=false"}, `{"id":"m1","publish":false}`},
		{[]string{"--url=" + "SERVICE", "--timeout=5s", "list-maps"}, `{}`},
		{[]string{"create-map", "--name", "true"}, `{"name":"true"}`},
		{[]string{"get-map", "true"}, `{"id":"true"}`},
		{[]string{"get-map", "--timeout", "5s", "false"}, `{"id":"false"}`},
		{[]string{"update-map", "--publish=true", "false"}, `{"id":"false","publish":true}`},
		// A value that is a switch's name is a value, not that switch.
		{[]string{"update-map", "--name", "publish", "true"}, `{"id":"true","name":"publish"}`},
		{[]string{"update-map", "--name", "--publish", "true"}, `{"id":"true","name":"--publish"}`},
		{[]string{"get-map", "--pretty=false", "true"}, `{"id":"true"}`},
		{[]string{"--help", "get-map", "m1"}, ""},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"ok": true}) })
			args := append([]string{}, tc.args...)
			for i, arg := range args {
				args[i] = strings.ReplaceAll(arg, "SERVICE", s.server.URL)
			}
			o := h.maps(args...)
			if tc.arguments == "" {
				if o.code != exitOK || !strings.Contains(o.stdout, "Usage: snaphop maps get-map") {
					t.Fatalf("exit %d, stdout %s, stderr %s", o.code, o.stdout, o.stderr)
				}
				return
			}
			o.success(t)
			if r := s.only(); r.Raw != tc.arguments {
				t.Fatalf("sent %s, want %s", r.Raw, tc.arguments)
			}
		})
	}
}

// TestLocalCommandsNeedNoService: products, help, version, schema, skill, workspace and verify-release
// read neither the addresses nor --timeout, so an address the environment gets wrong does not stop them.
func TestLocalCommandsNeedNoService(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	h.vars["SNAPHOP_MAPS_URL"] = "http://192.168.1.10:8084"
	for _, args := range [][]string{{"help"}, {"help", "maps"}, {"help", "maps", "get-map"}, {"help", "auth"}, {"version"}, {"schema"},
		{"skill"}, {"products"}, {"workspace", "list"}, {"version", "--timeout", "soon"}} {
		if o := h.run(args...); o.code != exitOK {
			t.Fatalf("%v: exit %d, stderr %s", args, o.code, o.stderr)
		}
	}
	p := h.maps("list-maps").failure(t, exitUsage, "INVALID_URL")
	if !strings.Contains(p.Message, "$SNAPHOP_MAPS_URL") || !strings.Contains(p.Hint, "$SNAPHOP_MAPS_URL") {
		t.Fatalf("error = %+v", p)
	}
	h.vars["SNAPHOP_MCP_URL"] = "ftp://nowhere"
	for _, args := range [][]string{{"help"}, {"version"}, {"products"}, {"workspace", "list"}} {
		if o := h.run(args...); o.code != exitOK {
			t.Fatalf("%v: exit %d, stderr %s", args, o.code, o.stderr)
		}
	}
	if p := h.run("sign", "ping").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "$SNAPHOP_MCP_URL") {
		t.Fatalf("error = %+v", p)
	}
	// With --url, the credential still reads the environment's addresses, and refuses them as wrong.
	if p := h.run("sign", "call", "x", "--url", "http://localhost:1").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "$SNAPHOP_MCP_URL") {
		t.Fatalf("error = %+v", p)
	}
	delete(h.vars, "SNAPHOP_MCP_URL")
	if p := h.maps("list-maps", "--url", "http://localhost:1").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "$SNAPHOP_MAPS_URL") {
		t.Fatalf("error = %+v", p)
	}
	h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_API_URL"] = "http://localhost:1", "ftp://nowhere"
	if p := h.run("sign", "ping").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "$SNAPHOP_API_URL") {
		t.Fatalf("error = %+v", p)
	}
	// $SNAPHOP_MCP_URL naming SnapHop Maps' own host is refused for every product.
	delete(h.vars, "SNAPHOP_MAPS_URL")
	h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_API_URL"] = "https://Maps.SnapHop.ai", ""
	if p := h.run("sign", "ping").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, LegacyMapsURL) {
		t.Fatalf("error = %+v", p)
	}
}

// TestStandardErrorIsOneDocumentPerLine, as the schema promises, even with --pretty.
func TestStandardErrorIsOneDocumentPerLine(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, never(t))
	o := h.maps("get-map", "--pretty")
	if lines := strings.Split(strings.TrimSpace(o.stderr), "\n"); o.code != exitUsage || len(lines) != 1 {
		t.Fatalf("stderr %q", o.stderr)
	}
}

// TestEveryDestructiveCommandNeedsConfirming holds the confirmations to the tool file: a tool its
// product calls destructive, explicitly, runs only with --yes, and nothing else asks for it.
func TestEveryDestructiveCommandNeedsConfirming(t *testing.T) {
	t.Parallel()
	destructive := 0
	for _, cmd := range mapsProduct().commands() {
		if !cmd.Destructive {
			continue
		}
		destructive++
		if !strings.Contains(cmd.Example, "--yes") {
			t.Errorf("%s's example has no --yes: %s", cmd.Name, cmd.Example)
		}
		_, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"id": "m1"}) })
		h.maps(cmd.Name, "m1").failure(t, exitUsage, "CONFIRMATION_REQUIRED")
		h.maps(cmd.Name, "m1", "--yes").success(t)
	}
	if destructive != 1 {
		t.Errorf("%d destructive commands; SnapHop Maps calls one tool destructive", destructive)
	}
}

// TestARedactedErrorStaysJSON: a secret the run knows can be digits that a number in an error also
// holds. Taken out of the text, it would leave no JSON, so it is taken out of each value instead.
func TestARedactedErrorStaysJSON(t *testing.T) {
	t.Parallel()
	// The program a token command names prints a number, which is no token, so the error holds it.
	const printed = "12345678"
	_, h := mapsHarness(t, never(t))
	inv := &invocation{env: defaults(h.env(nil, io.Discard, io.Discard)), ctx: context.Background()}
	inv.known = []string{printed}
	document := inv.redactValue(map[string]any{"limit": json.Number(printed), "used": json.Number("7"),
		"list": []any{json.Number(printed), "a " + printed, true, nil}, printed: "named"})
	want := map[string]any{"limit": "[REDACTED]", "used": json.Number("7"), "list": []any{"[REDACTED]", "a [REDACTED]", true, nil}, "[REDACTED]": "named"}
	if !reflect.DeepEqual(document, want) {
		t.Fatalf("redacted %v", document)
	}
	var stderr strings.Builder
	inv.env.Stderr = &stderr
	inv.emit([]byte(`{"error":{"code":"X","limit":12345678}}`))
	if stderr.String() != `{"error":{"code":"X","limit":"[REDACTED]"}}`+"\n" {
		t.Fatalf("stderr %s", stderr.String())
	}
}

func TestAnAnswerThatCannotBePrintedIsReported(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args []string
		hint string
	}{
		{[]string{"maps", "create-map", "--name", "N"}, "list-maps"},
		{[]string{"maps", "get-map", "m1"}, "safe to repeat"},
		{[]string{"maps", "ping"}, "Run it again"},
		{[]string{"maps"}, "Run it again"},
		{[]string{"version"}, "Run it again"},
		{[]string{"help"}, "Run it again"},
		{nil, "Run it again"},
		{[]string{"maps", "get-map", "--help"}, "Run it again"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"id": "m1"}) })
			h.stdout = failingWriter{}
			if p := h.run(tc.args...).failure(t, exitUnwritten, "OUTPUT_FAILED"); !strings.Contains(p.Hint, tc.hint) {
				t.Fatalf("hint = %q, want %q", p.Hint, tc.hint)
			}
		})
	}
}
