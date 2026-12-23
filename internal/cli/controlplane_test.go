package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// controlPlaneToken is shaped as the control plane mints its API tokens: sh_, an 8-character prefix, _ and
// a 43-character secret, each base64url.
var controlPlaneToken = "sh_Ab3_x-9Z_" + strings.Repeat("Qw7-", 10) + "Rt_"

// behindTheControlPlane is a fake of SnapHop Maps behind the control plane, at /maps, with a harness whose
// $SNAPHOP_TOKEN is for it.
func behindTheControlPlane(t *testing.T, respond func(request) answer) (*service, *harness) {
	t.Helper()
	s := newServiceAt(t, "/maps", respond)
	h := newHarness(t, s)
	h.vars["SNAPHOP_MAPS_URL"] = s.server.URL + "/maps"
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	return s, h
}

// gatewayError is an error as the control plane's gateway or SnapHop Maps writes one.
func gatewayError(status int, code, message string) answer {
	body, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": message}, "requestId": "r1"})
	return answer{status: status, header: http.Header{"Content-Type": {"application/json"}}, body: string(body)}
}

// apiMoved is SnapHop Maps' answer on its own address once it runs behind the control plane.
func apiMoved() answer {
	return gatewayError(http.StatusGone, "API_MOVED", "SnapHop Maps' API moved to https://api.snaphop.ai/v1/workspaces/{workspace}/maps/ "+
		"and its MCP server to https://mcp.snaphop.ai/maps. Maps API keys no longer work. Create an API token at https://dash.snaphop.ai.")
}

func TestATokenGoesToTheControlPlaneAsABearerHeader(t *testing.T) {
	t.Parallel()
	s, h := behindTheControlPlane(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	// An old SnapHop Maps API key in the environment is no longer read.
	h.vars["SNAPHOP_MAPS_API_KEY"] = "shk_legacy_key"
	h.run("list-maps").success(t)
	r := s.only()
	if r.Auth != "Bearer "+controlPlaneToken || r.Arguments["apiKey"] != nil {
		t.Fatalf("Authorization %q, arguments %v", r.Auth, r.Arguments)
	}
	// The flag still comes first.
	h.run("list-maps", "--api-key", "sh_flag_token").success(t)
	if r := s.received()[1]; r.Auth != "Bearer sh_flag_token" {
		t.Fatalf("Authorization %q", r.Auth)
	}
}

// TestTheControlPlaneIsTheDefaultService is Stack ADR 0022, decision 2: with or without a token, and
// whatever old SnapHop Maps API key is set, commands go to SnapHop Maps behind the control plane.
func TestTheControlPlaneIsTheDefaultService(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, token, key, source string
	}{
		{name: "token", token: controlPlaneToken, source: "token"},
		{name: "token and key", token: controlPlaneToken, key: "shk_legacy_key", source: "token"},
		{name: "key", key: "shk_legacy_key", source: "none"},
		{name: "neither", source: "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			h.vars["SNAPHOP_TOKEN"], h.vars["SNAPHOP_MAPS_API_KEY"] = tc.token, tc.key
			out := h.run("credentials").success(t)
			if out["url"] != DefaultURL || out["endpoint"] != DefaultURL || out["keySource"] != tc.source {
				t.Fatalf("credentials = %v", out)
			}
		})
	}
}

func TestTheMCPEndpoint(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"https://maps.snaphop.ai":      "https://maps.snaphop.ai/mcp",
		"https://maps.snaphop.ai/":     "https://maps.snaphop.ai/mcp",
		"https://maps.snaphop.ai/mcp":  "https://maps.snaphop.ai/mcp",
		"https://mcp.snaphop.ai/maps":  "https://mcp.snaphop.ai/maps",
		"https://MCP.snaphop.ai/maps/": "https://mcp.snaphop.ai/maps",
		"http://localhost:8084":        "http://localhost:8084/mcp",
	}
	for raw, want := range cases {
		service, err := serviceURL(raw, "--url")
		if got := (&invocation{service: service}).endpoint(); err != nil || got != want {
			t.Errorf("endpoint of %q = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestATokenOnlyGoesToItsService(t *testing.T) {
	t.Parallel()
	s := newService(t, never(t))
	h := newHarness(t, s)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	// The environment names the fake as the token's service; --url alone sends it nowhere else.
	p := h.run("list-maps", "--url", "http://localhost:1").failure(t, exitUsage, "API_KEY_REQUIRED")
	if !strings.Contains(p.Hint, "$SNAPHOP_TOKEN is only sent to $SNAPHOP_MAPS_URL") {
		t.Fatalf("hint %q", p.Hint)
	}
	if out := h.run("credentials", "--url", "http://localhost:1").success(t); out["keySource"] != "none" {
		t.Fatalf("credentials = %v", out)
	}
	// Without $SNAPHOP_MAPS_URL, the token is for the control plane alone.
	delete(h.vars, "SNAPHOP_MAPS_URL")
	h.run("list-maps", "--url", s.server.URL).failure(t, exitUsage, "API_KEY_REQUIRED")
	// --url naming the environment's service sends it, in any spelling of that address.
	ok := newService(t, func(request) answer { return tool(map[string]any{"maps": []any{}}) })
	h = newHarness(t, ok)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	h.run("list-maps", "--url", ok.server.URL+"/").success(t)
	if r := ok.only(); r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("Authorization %q", r.Auth)
	}
	// An environment that names no valid service sends it nowhere.
	h.vars["SNAPHOP_MAPS_URL"] = "ftp://nowhere"
	h.run("list-maps", "--url", ok.server.URL).failure(t, exitUsage, "API_KEY_REQUIRED")
	// Without any token, the hint says how to make one, and that SnapHop Maps API keys are no longer read.
	h = newHarness(t, s)
	h.vars["SNAPHOP_MAPS_API_KEY"] = "shk_legacy_key"
	p = h.run("list-maps").failure(t, exitUsage, "API_KEY_REQUIRED")
	if !strings.HasPrefix(p.Hint, tokenHint) || !strings.Contains(p.Hint, "no longer reads them") || !strings.Contains(p.Message, "Nothing was sent") {
		t.Fatalf("error %+v", p)
	}
}

// TestAToolThatMovedIsTheServicesToRefuse: call still reaches any tool, and the service answers
// UNKNOWN_TOOL for one that moved to dash, with a hint that names dash.
func TestAToolThatMovedIsTheServicesToRefuse(t *testing.T) {
	t.Parallel()
	s, h := behindTheControlPlane(t, func(request) answer {
		return refusal(map[string]any{"error": map[string]any{"code": "UNKNOWN_TOOL", "message": "There is no tool named that"}})
	})
	p := h.run("call", "list_members").failure(t, exitRefused, "UNKNOWN_TOOL")
	if p.Hint != refusalHints["UNKNOWN_TOOL"] || !strings.Contains(p.Hint, DashboardURL) || s.only().Tool != "list_members" {
		t.Fatalf("error %+v", p)
	}
}

func TestAPIMovedSaysWhereToGo(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"list-maps"}, {"ping"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			s := newService(t, func(request) answer { return apiMoved() })
			h := newHarness(t, s)
			h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
			o := h.run(args...)
			p := o.failure(t, exitRefused, "API_MOVED")
			if p.Status != http.StatusGone || !strings.Contains(p.Message, DefaultURL) {
				t.Fatalf("error %+v", p)
			}
			for _, want := range []string{DefaultURL, DashboardURL, "$SNAPHOP_TOKEN", "No SnapHop Maps API key works"} {
				if !strings.Contains(p.Hint, want) {
					t.Errorf("hint %q lacks %q", p.Hint, want)
				}
			}
			var detail map[string]string
			if json.Unmarshal(p.Detail, &detail) != nil || detail["mcpUrl"] != DefaultURL || detail["tokens"] != DashboardURL {
				t.Fatalf("detail %s", p.Detail)
			}
			// Nothing is sent anywhere else, and the token is not printed.
			if len(s.received()) != 1 || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("%d requests; stderr %s", len(s.received()), o.stderr)
			}
		})
	}
	// A 410 that is not the service's own is no move.
	s := newService(t, func(request) answer { return answer{status: http.StatusGone, body: "gone"} })
	h := newHarness(t, s)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	h.run("list-maps").failure(t, exitTransport, "HTTP_410")
}

func TestTheControlPlanesRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		answer answer
		code   string
		hint   string
	}{
		{gatewayError(http.StatusUnauthorized, "TOKEN_INVALID", "API token is invalid, expired, or revoked"), "API_KEY_INVALID", "create a new API token"},
		{gatewayError(http.StatusForbidden, "SCOPE_DENIED", "Token has no scopes for this product"), "SCOPE_DENIED", "may not have SnapHop Maps"},
		{gatewayError(http.StatusForbidden, "WORKSPACE_FORBIDDEN", "Token is not authorized for this workspace"), "WORKSPACE_FORBIDDEN", "maps:workspace:read"},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			_, h := behindTheControlPlane(t, func(request) answer { return tc.answer })
			o := h.run("list-maps")
			p := o.failure(t, exitRefused, tc.code)
			if !strings.Contains(p.Hint, tc.hint) || !strings.Contains(p.Hint, DashboardURL) || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("error %+v; stderr %s", p, o.stderr)
			}
		})
	}
	// Such a code from something else, without the service's own body, is not the control plane's refusal.
	_, h := behindTheControlPlane(t, func(request) answer { return answer{status: http.StatusForbidden, body: "forbidden"} })
	h.run("list-maps").failure(t, exitTransport, "HTTP_403")
}

func TestRPCCommandsSendTheToken(t *testing.T) {
	t.Parallel()
	s, h := behindTheControlPlane(t, func(r request) answer {
		if r.Method == "tools/list" {
			return result(map[string]any{"tools": []any{}})
		}
		return result(map[string]any{})
	})
	for _, command := range []string{"tools", "guide", "ping"} {
		h.run(command).success(t)
	}
	for _, r := range s.received() {
		if r.Auth != "Bearer "+controlPlaneToken {
			t.Fatalf("%s sent Authorization %q", r.Method, r.Auth)
		}
	}
	// Without a token for the service, they send none.
	other := newService(t, func(request) answer { return result(map[string]any{}) })
	h.run("ping", "--url", other.server.URL).success(t)
	if r := other.only(); r.Auth != "" {
		t.Fatalf("ping sent Authorization %q", r.Auth)
	}
}

func TestNoErrorEchoesAToken(t *testing.T) {
	t.Parallel()
	// The run's own token, and one it never knew of, are both taken out of what a body echoes.
	unknown := "sh_Zz9-Yy8x_" + strings.Repeat("aB3-", 10) + "xYz"
	_, h := behindTheControlPlane(t, func(request) answer {
		return answer{status: http.StatusBadRequest, body: "bad token " + controlPlaneToken + " or " + unknown}
	})
	o := h.run("list-maps")
	o.failure(t, exitTransport, "HTTP_400")
	if strings.Contains(o.stderr, controlPlaneToken) || strings.Contains(o.stderr, unknown) || !strings.Contains(o.stderr, "[REDACTED] or [REDACTED]") {
		t.Fatalf("stderr %s", o.stderr)
	}
	if !keyShape.MatchString(unknown) {
		t.Fatal("a control plane token is not shaped as a key")
	}
}

// TestTheToolsAreThePlatformsTools holds testdata/tools.json to snaphop-maps' McpTools.PLATFORM: behind
// the control plane, SnapHop Maps offers these ten tools, none of which takes an apiKey.
func TestTheToolsAreThePlatformsTools(t *testing.T) {
	t.Parallel()
	platform := []string{"get_installation", "create_map", "list_maps", "get_map", "update_map", "publish_map", "list_releases",
		"rollback_map", "withdraw_map", "list_activity"}
	var listed struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	data, _ := testdata.ReadFile("testdata/tools.json")
	if err := json.Unmarshal(data, &listed); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		if _, takesKey := tool.InputSchema.Properties["apiKey"]; takesKey {
			t.Errorf("%s takes an apiKey", tool.Name)
		}
	}
	if strings.Join(names, " ") != strings.Join(platform, " ") {
		t.Fatalf("tools %v, want %v", names, platform)
	}
}

// TestSnapHopMapsOwnHostIsRefused: it has served no MCP server since 2026-12-01 and takes no token, so
// no command goes there, whether --url or the environment names it, in any spelling.
func TestSnapHopMapsOwnHostIsRefused(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"https://maps.snaphop.ai/mcp", "https://maps.snaphop.ai.", "https://maps.snaphop.ai:443",
		"HTTPS://MAPS.SNAPHOP.AI", "https://Maps.SnapHop.AI./mcp/"} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
			p := h.run("list-maps", "--url", address).failure(t, exitUsage, "INVALID_URL")
			if !strings.Contains(p.Message, "--url names "+LegacyURL) || !strings.Contains(p.Hint, DefaultURL) {
				t.Fatalf("error %+v", p)
			}
			h.vars["SNAPHOP_MAPS_URL"] = address
			if p := h.run("credentials").failure(t, exitUsage, "INVALID_URL"); !strings.Contains(p.Message, "$SNAPHOP_MAPS_URL names") {
				t.Fatalf("error %+v", p)
			}
		})
	}
	for address, legacy := range map[string]bool{"https://maps.snaphop.ai": true, DefaultURL: false,
		"https://maps.snaphop.ai.example.com": false, "http://localhost:8084": false, "%": false} {
		if legacyHost(address) != legacy {
			t.Errorf("legacyHost(%q) = %v", address, !legacy)
		}
	}
}

func TestOnlyTheControlPlanesTokenRefusalsAreAboutTheToken(t *testing.T) {
	t.Parallel()
	correlated := func(a answer) answer {
		if a.header == nil {
			a.header = http.Header{}
		}
		a.header.Set("X-SnapHop-Correlation-Id", "req_7f3a")
		return a
	}
	cases := []struct {
		name   string
		answer answer
		exit   int
		code   string
		hint   string
		known  bool
	}{
		{"token required", gatewayError(http.StatusUnauthorized, "TOKEN_REQUIRED", "An API token is required"), exitRefused, "TOKEN_REQUIRED", tokenHint, false},
		{"assertion expired", answer{status: http.StatusUnauthorized, body: `{"error":"ASSERTION_EXPIRED"}`}, exitTransport, "ASSERTION_EXPIRED", "Try again", true},
		{"assertion replayed", answer{status: http.StatusUnauthorized, body: `{"error":"ASSERTION_REPLAYED"}`}, exitTransport, "ASSERTION_REPLAYED", "Try again", true},
		{"another code", gatewayError(http.StatusUnauthorized, "SESSION_ENDED", "Ended"), exitTransport, "SESSION_ENDED", "Try again", true},
		{"a sentence", answer{status: http.StatusUnauthorized, body: `{"error":"Not allowed here"}`}, exitTransport, "HTTP_401", "Try again", true},
		{"signing unavailable", gatewayError(http.StatusServiceUnavailable, "SIGNING_UNAVAILABLE", "The gateway cannot sign requests"), exitTransport, "SIGNING_UNAVAILABLE", "did not pass the request on", true},
		{"upstream busy", gatewayError(http.StatusServiceUnavailable, "UPSTREAM_BUSY", "The product is busy. Try again shortly."), exitTransport, "UPSTREAM_BUSY", "did not pass the request on", true},
		{"product not found", gatewayError(http.StatusNotFound, "PRODUCT_NOT_FOUND", "Unknown product"), exitTransport, "PRODUCT_NOT_FOUND", DefaultURL, true},
		{"route not found", gatewayError(http.StatusNotFound, "NOT_FOUND", "Unknown gateway route"), exitTransport, "NOT_FOUND", DefaultURL, true},
		{"another refusal", answer{status: http.StatusBadRequest, body: "bad"}, exitTransport, "HTTP_400", DefaultURL, true},
		{"unreadable", answer{status: http.StatusOK, body: "<html>"}, exitTransport, "INVALID_RESPONSE", DefaultURL, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, h := behindTheControlPlane(t, func(request) answer { return correlated(tc.answer) })
			p := h.run("list-maps").failure(t, tc.exit, tc.code)
			if !strings.Contains(p.Hint, tc.hint) || p.CorrelationID != "req_7f3a" || strings.Contains(p.Hint, LegacyURL) {
				t.Fatalf("error %+v", p)
			}
			if tc.exit == exitTransport && (p.OutcomeKnown == nil || *p.OutcomeKnown != tc.known) {
				t.Fatalf("outcomeKnown %v", p.OutcomeKnown)
			}
		})
	}
	// A 503 the control plane did not name may have been carried out.
	_, h := behindTheControlPlane(t, func(request) answer { return answer{status: http.StatusServiceUnavailable} })
	if p := h.run("list-maps").failure(t, exitTransport, "HTTP_503"); *p.OutcomeKnown {
		t.Fatalf("error %+v", p)
	}
}

func TestARefusalCarriesItsCorrelationID(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`{"error": {"code": "MAP_NOT_FOUND", "message": "No such map"}}`:                            "req_1",
		`{"error": {"code": "MAP_NOT_FOUND", "message": "No such map", "correlationId": "theirs"}}`: "theirs",
	}
	for body, want := range cases {
		_, h := behindTheControlPlane(t, func(request) answer {
			var structured any
			_ = json.Unmarshal([]byte(body), &structured)
			a := refusal(structured)
			a.header = http.Header{"X-Snaphop-Correlation-Id": {"req_1"}}
			return a
		})
		if p := h.run("get-map", "m1").failure(t, exitRefused, "MAP_NOT_FOUND"); p.CorrelationID != want {
			t.Fatalf("correlationId %q, want %q", p.CorrelationID, want)
		}
	}
	_, h := behindTheControlPlane(t, func(request) answer {
		a := refusal("no")
		a.header = http.Header{"X-Snaphop-Correlation-Id": {"req_2"}}
		return a
	})
	if p := h.run("get-map", "m1").failure(t, exitRefused, "REFUSED"); p.CorrelationID != "req_2" {
		t.Fatalf("error %+v", p)
	}
}

func TestAPartOfATokenIsRedacted(t *testing.T) {
	t.Parallel()
	for _, part := range []string{"sh_Ab3_x-9Z_Qw7-Qw7-", "sh_Ab3_x-9Z_Qw7-Qw7-Qw7-Qw7-Qw7"} {
		if got := keyShape.ReplaceAllString("token "+part+" end", "[REDACTED]"); got != "token [REDACTED] end" {
			t.Errorf("%q redacted as %q", part, got)
		}
	}
}
