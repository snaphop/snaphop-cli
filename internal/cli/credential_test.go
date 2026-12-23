package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/snaphop/snaphop-cli/internal/credentials"
)

// session is shaped as an agent session on a contained VM.
const session = "ses_Vm7-agent-session-0001"

// keep records a kept token in the harness's credentials file, as auth login would.
func keep(t *testing.T, h *harness, kept credentials.Token, active bool) {
	t.Helper()
	path, _ := credentials.DefaultPath(h.config)
	store := credentials.Store{Path: path}
	if kept.Storage == "" {
		kept.Storage = credentials.StorageFile
	}
	if err := store.Update(func(state *credentials.State) error {
		state.Tokens = append(state.Tokens, kept)
		if active {
			state.Active = kept.Workspace
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// anyPath answers every MCP request on any path, with a tool's result, and every other request 204.
func anyPath(t *testing.T) *service {
	t.Helper()
	s := newServiceAt(t, "", func(r request) answer {
		if r.Method == http.MethodDelete {
			return answer{status: http.StatusNoContent}
		}
		return tool(map[string]any{"ok": true})
	})
	return s
}

// carried says whether any request to s carried a credential.
func carried(s *service) bool {
	for _, r := range s.received() {
		if r.Auth != "" || r.Session != "" {
			return true
		}
	}
	return false
}

// TestNoRequestCarriesATokenToAHostItIsNotBoundTo is Stack ADR 0022, decision 5: a token from the
// environment goes only to the address the environment names, a kept token only to the control plane
// that minted it, and an agent session only to the host's proxy. Whatever points a command elsewhere,
// --url or another plane, the other host receives no credential.
func TestNoRequestCarriesATokenToAHostItIsNotBoundTo(t *testing.T) {
	t.Parallel()
	type source struct {
		name string
		set  func(h *harness, bound *service)
	}
	sources := []source{
		{"token", func(h *harness, _ *service) { h.vars["SNAPHOP_TOKEN"] = controlPlaneToken }},
		{"token command", func(h *harness, _ *service) {
			h.vars["SNAPHOP_TOKEN_COMMAND"] = `["token-printer"]`
			h.program = func(context.Context, []string, []byte, int) ([]byte, error) {
				return []byte(controlPlaneToken + "\n"), nil
			}
		}},
		{"kept token", func(h *harness, bound *service) {
			keep(h.t, h, credentials.Token{Workspace: "ws_1", MCPURL: bound.server.URL, APIURL: bound.server.URL, Secret: controlPlaneToken}, true)
		}},
		{"agent session", func(h *harness, _ *service) { h.vars["SNAPHOP_AGENT_SESSION"] = session }},
	}
	for _, src := range sources {
		for _, args := range [][]string{{"maps", "list-maps"}, {"maps", "ping"}, {"sign", "call", "x"}, {"jobrobot", "tools"}} {
			t.Run(src.name+" "+strings.Join(args, " "), func(t *testing.T) {
				t.Parallel()
				bound, other := anyPath(t), anyPath(t)
				h := newHarness(t, nil).plane(bound)
				src.set(h, bound)
				// It reaches the host it is bound to.
				h.run(args...).success(t)
				if !carried(bound) {
					t.Fatalf("the bound host received no credential: %+v", bound.received())
				}
				// --url naming another host sends it nowhere, and a tool call is refused unsent.
				for _, url := range []string{other.server.URL, other.server.URL + "/" + args[0], strings.Replace(other.server.URL, "127.0.0.1", "localhost", 1)} {
					o := h.run(append(args, "--url", url)...)
					if args[1] != "ping" && args[1] != "tools" {
						o.failure(t, exitUsage, "TOKEN_NOT_FOR_ADDRESS")
					}
				}
				// Another plane, named by the environment, gets nothing the first plane's.
				if src.name == "kept token" {
					h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_API_URL"] = other.server.URL, other.server.URL
					if o := h.run(args...); args[1] != "ping" && args[1] != "tools" {
						o.failure(t, exitUsage, "NO_TOKEN")
					}
					h.run("auth", "logout").failure(t, exitUsage, "NOT_SIGNED_IN")
				}
				if carried(other) {
					t.Fatalf("another host received a credential: %+v", other.received())
				}
			})
		}
	}
}

// TestAKeptTokenForTheDefaultPlaneGoesNowhereElse: one minted by https://mcp.snaphop.ai is never sent to
// a plane $SNAPHOP_MCP_URL names, nor to --url, nor revoked anywhere but https://api.snaphop.ai.
func TestAKeptTokenForTheDefaultPlaneGoesNowhereElse(t *testing.T) {
	t.Parallel()
	other := anyPath(t)
	h := newHarness(t, nil)
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: DefaultMCPURL, APIURL: DefaultAPIURL, Secret: controlPlaneToken}, true)
	if p := h.maps("list-maps", "--url", other.server.URL).failure(t, exitUsage, "TOKEN_NOT_FOR_ADDRESS"); !strings.Contains(p.Message, mapsURL) {
		t.Fatalf("error %+v", p)
	}
	h.vars["SNAPHOP_MCP_URL"] = other.server.URL
	h.maps("list-maps").failure(t, exitUsage, "NO_TOKEN")
	h.maps("ping").success(t)
	h.run("auth", "logout").failure(t, exitUsage, "NOT_SIGNED_IN")
	// Even with only its API overridden, it is not revoked there.
	h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_API_URL"] = "", other.server.URL
	h.run("auth", "logout").failure(t, exitUsage, "NOT_SIGNED_IN")
	if carried(other) {
		t.Fatalf("another host received a credential: %+v", other.received())
	}
}

// TestAnAgentSessionGoesOnlyToTheProxy: it is a header of its own, with no Authorization, and needs
// $SNAPHOP_MCP_URL to name a proxy that is not the control plane itself.
func TestAnAgentSessionGoesOnlyToTheProxy(t *testing.T) {
	t.Parallel()
	proxy := anyPath(t)
	h := newHarness(t, nil).plane(proxy)
	h.vars["SNAPHOP_AGENT_SESSION"] = session
	// It wins over every token.
	h.vars["SNAPHOP_TOKEN"], h.vars["SNAPHOP_TOKEN_COMMAND"] = controlPlaneToken, `["never-run"]`
	o := h.maps("list-maps")
	o.success(t)
	if r := proxy.only(); r.Session != session || r.Auth != "" || r.Path != "/maps" {
		t.Fatalf("request %+v", r)
	}
	if strings.Contains(o.stdout+o.stderr, session) {
		t.Fatalf("output shows the session: %s %s", o.stdout, o.stderr)
	}
	if out := h.run("auth", "status").success(t); out["source"] != "agentSession" || !strings.Contains(out["mcpUrl"].(string), "proxy") {
		t.Fatalf("status %v", out)
	}
	// Without a proxy, it would go to the control plane: refused unsent.
	// Nor to any other host on snaphop.ai.
	for _, mcp := range []string{"", DefaultMCPURL, "https://MCP.snaphop.ai.", "https://snaphop.ai", "https://api.snaphop.ai", "https://proxy.eu.SnapHop.ai:8443/x"} {
		h.vars["SNAPHOP_MCP_URL"] = mcp
		h.maps("list-maps").failure(t, exitUsage, "AGENT_SESSION_WITHOUT_PROXY")
	}
	// $SNAPHOP_MAPS_URL is not the proxy.
	h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_MAPS_URL"] = proxy.server.URL, proxy.server.URL+"/mcp"
	h.maps("list-maps").failure(t, exitUsage, "TOKEN_NOT_FOR_ADDRESS")
	delete(h.vars, "SNAPHOP_MAPS_URL")
	h.vars["SNAPHOP_AGENT_SESSION"] = "sh_not_a_session"
	h.maps("list-maps").failure(t, exitUsage, "INVALID_AGENT_SESSION")
	if len(proxy.received()) != 1 {
		t.Fatalf("%d requests", len(proxy.received()))
	}
}

// TestCredentialsAreChosenInOrder: a session, then a token command, then $SNAPHOP_TOKEN, then a kept
// token, as Stack ADR 0022 sets, and --workspace chooses among kept ones only.
func TestCredentialsAreChosenInOrder(t *testing.T) {
	t.Parallel()
	s := anyPath(t)
	h := newHarness(t, nil).plane(s)
	keep(t, h, credentials.Token{Workspace: "ws_kept", MCPURL: s.server.URL, APIURL: s.server.URL, Secret: otherToken}, true)
	command := "sh_Cmd4_tok_" + strings.Repeat("c", 43)
	h.program = func(context.Context, []string, []byte, int) ([]byte, error) { return []byte(command), nil }
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	h.vars["SNAPHOP_TOKEN_COMMAND"] = `["printer"]`
	steps := []struct {
		unset, want, source string
	}{
		{"", "Bearer " + command, "tokenCommand"},
		{"SNAPHOP_TOKEN_COMMAND", "Bearer " + controlPlaneToken, "token"},
		{"SNAPHOP_TOKEN", "Bearer " + otherToken, "kept"},
	}
	for i, step := range steps {
		delete(h.vars, step.unset)
		h.maps("list-maps").success(t)
		if r := s.received()[i]; r.Auth != step.want {
			t.Fatalf("step %d sent %q, want %q", i, r.Auth, step.want)
		}
		if out := h.run("auth", "status").success(t); out["source"] != step.source {
			t.Fatalf("status %v", out)
		}
	}
	// --workspace names a kept one; with a token in the environment, it is ignored, with a warning.
	keep(t, h, credentials.Token{Workspace: "ws_two", MCPURL: s.server.URL, APIURL: s.server.URL, Secret: controlPlaneToken}, false)
	h.maps("list-maps", "--workspace", "ws_two").success(t)
	if r := s.received()[3]; r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("sent %q", r.Auth)
	}
	h.vars["SNAPHOP_TOKEN"] = otherToken
	if o := h.maps("list-maps", "--workspace", "ws_two"); strings.Join(o.warnings(t), " ") != "WORKSPACE_IGNORED" || o.code != exitOK {
		t.Fatalf("stderr %s", o.stderr)
	}
	delete(h.vars, "SNAPHOP_TOKEN")
	h.maps("list-maps", "--workspace", "ws_none").failure(t, exitUsage, "NOT_SIGNED_IN")
	h.maps("list-maps", "--workspace", "two").failure(t, exitUsage, "INVALID_WORKSPACE")
}

func TestAnEnvironmentTokenMustBeAToken(t *testing.T) {
	t.Parallel()
	for _, token := range []string{"shk_legacy", controlPlaneToken + "\n", " " + controlPlaneToken, "Bearer " + controlPlaneToken} {
		_, h := mapsHarness(t, never(t))
		h.vars["SNAPHOP_TOKEN"] = token
		o := h.maps("list-maps")
		o.failure(t, exitUsage, "INVALID_TOKEN")
		if strings.Contains(o.stderr, controlPlaneToken) {
			t.Fatalf("stderr %s", o.stderr)
		}
	}
}

// TestNoTokenSaysHowToGetOne, and that a SnapHop Maps API key is no longer read.
func TestNoTokenSaysHowToGetOne(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, never(t))
	delete(h.vars, "SNAPHOP_TOKEN")
	h.vars["SNAPHOP_MAPS_API_KEY"] = "sh_agent_" + strings.Repeat("Q", 43)
	p := h.maps("list-maps").failure(t, exitUsage, "NO_TOKEN")
	for _, want := range []string{DashboardURL, "$SNAPHOP_TOKEN", "auth login --with-token", "maps:workspace:read"} {
		if !strings.Contains(p.Hint, want) {
			t.Errorf("hint %q lacks %q", p.Hint, want)
		}
	}
	h.run("sign", "call", "x", "--url", "http://localhost:1").failure(t, exitUsage, "NO_TOKEN")
}

func gatewayError(status int, code, message string) answer {
	body, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": message}, "requestId": "r1"})
	return answer{status: status, header: http.Header{"Content-Type": {"application/json"}}, body: string(body)}
}

func TestAPIMovedSaysWhereToGo(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"list-maps"}, {"ping"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer {
				return gatewayError(http.StatusGone, "API_MOVED", "SnapHop Maps' API moved to https://api.snaphop.ai.")
			})
			o := h.maps(args...)
			p := o.failure(t, exitRefused, "API_MOVED")
			for _, want := range []string{mapsURL, DashboardURL, "$SNAPHOP_TOKEN", "No SnapHop Maps API key works"} {
				if !strings.Contains(p.Hint, want) {
					t.Errorf("hint %q lacks %q", p.Hint, want)
				}
			}
			var detail map[string]string
			if json.Unmarshal(p.Detail, &detail) != nil || detail["mcpUrl"] != mapsURL || detail["tokens"] != DashboardURL {
				t.Fatalf("detail %s", p.Detail)
			}
			if strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("stderr %s", o.stderr)
			}
		})
	}
	_, h := mapsHarness(t, func(request) answer { return answer{status: http.StatusGone, body: "gone"} })
	h.maps("list-maps").failure(t, exitTransport, "HTTP_410")
}

func TestTheControlPlanesRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		answer answer
		header bool
		code   string
		hint   string
	}{
		{gatewayError(http.StatusUnauthorized, "TOKEN_INVALID", "API token is invalid, expired, or revoked"), true, "TOKEN_INVALID", "Ask the user for a new token"},
		{gatewayError(http.StatusUnauthorized, "TOKEN_INVALID", "API token is invalid"), false, "TOKEN_INVALID", "create an API token"},
		{gatewayError(http.StatusUnauthorized, "TOKEN_REQUIRED", "An API token is required"), false, "TOKEN_REQUIRED", "create an API token"},
		{gatewayError(http.StatusForbidden, "SCOPE_DENIED", "Token has no scopes for this product"), true, "SCOPE_DENIED", "maps:workspace:read"},
		{gatewayError(http.StatusForbidden, "WORKSPACE_FORBIDDEN", "Token is not authorized for this workspace"), true, "WORKSPACE_FORBIDDEN", "may not have SnapHop Maps"},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return tc.answer })
			args := []string{"list-maps"}
			if !tc.header {
				delete(h.vars, "SNAPHOP_TOKEN")
				args = []string{"ping"}
			}
			o := h.maps(args...)
			p := o.failure(t, exitRefused, tc.code)
			if !strings.Contains(p.Hint, tc.hint) || !strings.Contains(p.Hint, DashboardURL) || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("error %+v; stderr %s", p, o.stderr)
			}
		})
	}
	// Such a code from something else, without the service's own body, is not the control plane's refusal.
	_, h := mapsHarness(t, func(request) answer { return answer{status: http.StatusForbidden, body: "forbidden"} })
	h.maps("list-maps").failure(t, exitTransport, "HTTP_403")
	// Sign's hint names no scopes it does not have.
	s := newServiceAt(t, "/sign", func(request) answer { return gatewayError(http.StatusForbidden, "SCOPE_DENIED", "No") })
	h = newHarness(t, nil).plane(s)
	h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
	if p := h.run("sign", "call", "x").failure(t, exitRefused, "SCOPE_DENIED"); !strings.Contains(p.Hint, "the scopes this needs") {
		t.Fatalf("error %+v", p)
	}
}

// TestOnlyAPersonCanIsARefusal: PERSON_REQUIRED, from the gateway or a product's tool, exits 3 and says to
// ask the person to do it on dash, with the product's reason.
func TestOnlyAPersonCanIsARefusal(t *testing.T) {
	t.Parallel()
	_, h := mapsHarness(t, func(request) answer {
		return gatewayError(http.StatusForbidden, "PERSON_REQUIRED", "Only a person may change billing")
	})
	p := h.maps("list-maps").failure(t, exitRefused, "PERSON_REQUIRED")
	if !strings.Contains(p.Hint, DashboardURL) || !strings.Contains(string(p.Detail), "billing") || p.Status != http.StatusForbidden {
		t.Fatalf("error %+v", p)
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
		code   string
		hint   string
		known  bool
	}{
		{"assertion expired", answer{status: http.StatusUnauthorized, body: `{"error":"ASSERTION_EXPIRED"}`}, "ASSERTION_EXPIRED", "Try again", true},
		{"another code", gatewayError(http.StatusUnauthorized, "SESSION_ENDED", "Ended"), "SESSION_ENDED", "Try again", true},
		{"a sentence", answer{status: http.StatusUnauthorized, body: `{"error":"Not allowed here"}`}, "HTTP_401", "Try again", true},
		{"a proxy's page", answer{status: http.StatusUnauthorized, body: "<html>401</html>"}, "HTTP_401", "Do not ask for a new token", true},
		{"signing unavailable", gatewayError(http.StatusServiceUnavailable, "SIGNING_UNAVAILABLE", "The gateway cannot sign requests"), "SIGNING_UNAVAILABLE", "did not pass the request on", true},
		{"upstream busy", gatewayError(http.StatusServiceUnavailable, "UPSTREAM_BUSY", "Busy"), "UPSTREAM_BUSY", "did not pass the request on", true},
		{"product not found", gatewayError(http.StatusNotFound, "PRODUCT_NOT_FOUND", "Unknown product"), "PRODUCT_NOT_FOUND", mapsURL, true},
		{"another refusal", answer{status: http.StatusBadRequest, body: "bad"}, "HTTP_400", mapsURL, true},
		{"unreadable", answer{status: http.StatusOK, body: "<html>"}, "INVALID_RESPONSE", mapsURL, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return correlated(tc.answer) })
			p := h.maps("list-maps").failure(t, exitTransport, tc.code)
			if !strings.Contains(p.Hint, tc.hint) || p.CorrelationID != "req_7f3a" || p.OutcomeKnown == nil || *p.OutcomeKnown != tc.known {
				t.Fatalf("error %+v", p)
			}
		})
	}
	// A 401 when nothing sent a token says nothing of tokens.
	_, h := mapsHarness(t, func(request) answer { return answer{status: http.StatusUnauthorized} })
	delete(h.vars, "SNAPHOP_TOKEN")
	if p := h.maps("ping").failure(t, exitTransport, "HTTP_401"); strings.Contains(p.Hint, "token") {
		t.Fatalf("error %+v", p)
	}
}

func TestARefusalCarriesItsCorrelationID(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`{"error": {"code": "MAP_NOT_FOUND", "message": "No such map"}}`:                            "req_1",
		`{"error": {"code": "MAP_NOT_FOUND", "message": "No such map", "correlationId": "theirs"}}`: "theirs",
		`"no"`: "req_1",
	}
	for body, want := range cases {
		_, h := mapsHarness(t, func(request) answer {
			var structured any
			_ = json.Unmarshal([]byte(body), &structured)
			a := refusal(structured)
			a.header = http.Header{"X-Snaphop-Correlation-Id": {"req_1"}}
			return a
		})
		code := map[bool]string{true: "REFUSED", false: "MAP_NOT_FOUND"}[body == `"no"`]
		if p := h.maps("get-map", "m1").failure(t, exitRefused, code); p.CorrelationID != want {
			t.Fatalf("correlationId %q, want %q", p.CorrelationID, want)
		}
	}
}

// TestAProposalExits8 is Stack ADR 0022, decision 7: a 202 with a pending action, or a result that waits
// for a person, is printed whole, with its link to dash, and exits 8 with a PROPOSED warning. A
// pre-approved one, applied, is done.
func TestAProposalExits8(t *testing.T) {
	t.Parallel()
	pending := map[string]any{"pending_action": "pa_01", "status": "waiting", "digest": "sha256:ab", "expires_at": "2026-12-24T09:00:00Z",
		"link": DashboardURL + "/pending/pa_01"}
	body, _ := json.Marshal(pending)
	cases := map[string]struct {
		answer answer
		exit   int
	}{
		"a 202":                {answer{status: http.StatusAccepted, header: http.Header{"X-Snaphop-Correlation-Id": {"req_9"}}, body: string(body)}, exitProposed},
		"a result that waits":  {tool(pending), exitProposed},
		"a pre-approved one":   {tool(map[string]any{"pending_action": "pa_01", "status": "applied"}), exitOK},
		"a 202 that is no one": {answer{status: http.StatusAccepted, body: `{"queued": true}`}, exitTransport},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, h := mapsHarness(t, func(request) answer { return tc.answer })
			o := h.maps("publish-map", "m1")
			if o.code != tc.exit {
				t.Fatalf("exit %d, want %d: %s %s", o.code, tc.exit, o.stdout, o.stderr)
			}
			if tc.exit != exitProposed {
				return
			}
			if out := decode(t, o.stdout); out["link"] != pending["link"] || out["pending_action"] != "pa_01" {
				t.Fatalf("stdout %s", o.stdout)
			}
			p := problem(t, strings.TrimSpace(o.stderr), "warning")
			if p.Code != "PROPOSED" || !strings.Contains(p.Hint, "do not repeat") {
				t.Fatalf("stderr %s", o.stderr)
			}
			// Its answer lost, the hint says where the person finds it, and not to propose it again.
			h.stdout = failingWriter{}
			if p := h.maps("publish-map", "m1").failure(t, exitUnwritten, "OUTPUT_FAILED"); !strings.Contains(p.Hint, "Pending actions") {
				t.Fatalf("error %+v", p)
			}
		})
	}
}

// TestNoOutputHoldsAToken: no command writes a token or a session it holds or read, to standard
// output or standard error, whatever the service echoes; there is no `auth login --print`.
func TestNoOutputHoldsAToken(t *testing.T) {
	t.Parallel()
	echo := func(r request) answer {
		if r.Method == "tools/call" && r.Tool == "echo_ok" {
			return tool(map[string]any{"seen": r.Auth + r.Session})
		}
		return answer{status: 502, body: `{"debug": {"authorization": "` + r.Auth + r.Session + `", "arguments": ` + r.Raw + `}}`}
	}
	s := newServiceAt(t, "", echo)
	unknown := "sh_agent_" + strings.Repeat("Q", 43)
	secrets := []string{controlPlaneToken, otherToken, session, unknown, "not-a-token-printed"}
	runs := []struct {
		vars map[string]string
		args []string
	}{
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", "list-maps"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", "call", "echo_ok"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", "list-maps", "--pretty"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"auth", "status"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"schema"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{controlPlaneToken}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", controlPlaneToken}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", "list-maps", unknown}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"--x", unknown, "maps"}},
		{map[string]string{"SNAPHOP_TOKEN": controlPlaneToken}, []string{"maps", "list-maps", "--args", `{"apiKey": "` + otherToken + `"}`}},
		{map[string]string{"SNAPHOP_AGENT_SESSION": session}, []string{"maps", "list-maps"}},
		{map[string]string{"SNAPHOP_AGENT_SESSION": session}, []string{"sign", "call", "echo_ok"}},
		{map[string]string{"SNAPHOP_TOKEN_COMMAND": `["printer"]`}, []string{"maps", "list-maps"}},
		{map[string]string{"SNAPHOP_TOKEN_COMMAND": `["bad-printer"]`}, []string{"maps", "list-maps"}},
		{map[string]string{"SNAPHOP_TOKEN": otherToken}, []string{"maps", "list-maps", "--url", "http://localhost:1"}},
		{map[string]string{"SNAPHOP_MAPS_API_KEY": unknown}, []string{"maps", "list-maps"}},
		{nil, []string{"auth", "login", "--with-token", "--workspace", "ws_1"}},
		{nil, []string{"auth", "status"}},
		{nil, []string{"workspace", "list"}},
		{nil, []string{"maps", "call", "echo_ok"}},
		{nil, []string{"auth", "logout"}},
		{nil, []string{"auth", "login", "--with-token", "--workspace", "ws_1"}},
	}
	h := newHarness(t, nil).plane(s)
	h.program = func(_ context.Context, argv []string, _ []byte, _ int) ([]byte, error) {
		if argv[0] == "bad-printer" {
			return []byte("not-a-token-printed"), nil
		}
		return []byte(controlPlaneToken), nil
	}
	for _, run := range runs {
		h.vars = map[string]string{"SNAPHOP_MCP_URL": s.server.URL, "SNAPHOP_API_URL": s.server.URL}
		for name, value := range run.vars {
			h.vars[name] = value
		}
		h.stdin = strings.NewReader(controlPlaneToken + "\n")
		o := h.run(run.args...)
		for _, secret := range secrets {
			if strings.Contains(o.stdout+o.stderr, secret) {
				t.Errorf("%v wrote %s:\nstdout %s\nstderr %s", run.args, secret, o.stdout, o.stderr)
			}
		}
	}
	// The kept token itself is in the file, and nowhere else this program writes.
	path, _ := credentials.DefaultPath(h.config)
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), controlPlaneToken) {
		t.Fatalf("credentials file %s, %v", data, err)
	}
}

// TestAPartOfATokenIsRedacted, as an error that cuts a body short leaves it.
func TestAPartOfATokenIsRedacted(t *testing.T) {
	t.Parallel()
	for _, part := range []string{"sh_Ab3_x-9Z_Qw7-Qw7-", "sh_Ab3_x-9Z_Qw7-Qw7-Qw7-Qw7-Qw7", "sh_agent_QQQQQQQQQQ"} {
		if got := secretShape.ReplaceAllString("token "+part+" end", "[REDACTED]"); got != "token [REDACTED] end" {
			t.Errorf("%q redacted as %q", part, got)
		}
	}
	if !tokenShape.MatchString(controlPlaneToken) || !tokenShape.MatchString(otherToken) || !sessionShape.MatchString(session) {
		t.Fatal("the test's secrets are not shaped as real ones")
	}
}
