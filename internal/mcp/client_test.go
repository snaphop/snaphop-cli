package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// answering is a client whose every request is answered with this status, headers and body.
func answering(status int, header http.Header, body string) *Client {
	return &Client{Endpoint: "https://maps.example/mcp", HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		if header == nil {
			header = http.Header{}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
}

func TestCallToolSendsOneStatelessRequest(t *testing.T) {
	t.Parallel()
	var got struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int    `json:"id"`
		Method  string `json:"method"`
		Params  struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checks := map[string]string{
			"Content-Type":         "application/json",
			"Accept":               "application/json, text/event-stream",
			"MCP-Protocol-Version": ProtocolVersion,
			"Authorization":        "Bearer shk_key",
			"User-Agent":           "snaphop-cli/test",
			"Origin":               "",
		}
		for header, want := range checks {
			if value := r.Header.Get(header); value != want {
				t.Errorf("%s = %q, want %q", header, value, want)
			}
		}
		if r.Method != http.MethodPost || r.URL.Path != "/mcp" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{}"}],"structuredContent":{"maps":[]}}}`)
	}))
	defer server.Close()
	client := &Client{Endpoint: server.URL + "/mcp", HTTP: server.Client(), UserAgent: "snaphop-cli/test"}
	result, err := client.CallTool(context.Background(), "list_maps", map[string]any{"x": 1}, Bearer("shk_key"))
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Structured) != `{"maps":[]}` || result.IsError {
		t.Fatalf("result = %s, %v", result.Structured, result.IsError)
	}
	if got.JSONRPC != "2.0" || got.ID != 1 || got.Method != "tools/call" || got.Params.Name != "list_maps" || got.Params.Arguments["x"] != 1.0 {
		t.Fatalf("request = %+v", got)
	}
}

func TestCallSendsNoAuthorizationWithoutAKey(t *testing.T) {
	t.Parallel()
	client := &Client{Endpoint: "https://maps.example/mcp", HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if _, sent := r.Header["Authorization"]; sent {
			t.Error("Authorization sent without a key")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{}}`))}, nil
	})}}
	result, err := client.Call(context.Background(), "ping", map[string]any{}, Credential{})
	if err != nil || string(result) != "{}" {
		t.Fatalf("Call = %s, %v", result, err)
	}
}

func TestCallToolReportsTheToolsRefusal(t *testing.T) {
	t.Parallel()
	client := answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"structuredContent":{"error":{"code":"MAP_NOT_FOUND","message":"No map"}}}}`)
	result, err := client.CallTool(context.Background(), "get_map", nil, Bearer("k"))
	if err != nil || !result.IsError || !strings.Contains(string(result.Structured), "MAP_NOT_FOUND") {
		t.Fatalf("CallTool = %+v, %v", result, err)
	}
}

func TestCallToolReadsTextWhenThereIsNoStructuredContent(t *testing.T) {
	t.Parallel()
	client := answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"image","text":"{}"},{"type":"text","text":"not json"},{"type":"text","text":"{\"id\":\"m1\"}"}]}}`)
	result, err := client.CallTool(context.Background(), "get_map", nil, Bearer("k"))
	if err != nil || string(result.Structured) != `{"id":"m1"}` {
		t.Fatalf("CallTool = %s, %v", result.Structured, err)
	}
}

// TestARefusalInWordsAloneIsARefusal is a tool that refuses with text that is not JSON: what it said
// is the result, and it is still a refusal, not an answer that cannot be read.
func TestARefusalInWordsAloneIsARefusal(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		`{"isError":true,"content":[{"type":"text","text":"Bad id"},{"type":"image","text":"x"},{"type":"text","text":"Give another"}]}`: `"Bad id\nGive another"`,
		`{"isError":true,"structuredContent":null}`: `""`,
	} {
		client := answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":`+body+`}`)
		result, err := client.CallTool(context.Background(), "get_map", nil, Bearer("k"))
		if err != nil || !result.IsError || string(result.Structured) != want {
			t.Fatalf("CallTool = %s, %v, %v; want %s", result.Structured, result.IsError, err, want)
		}
	}
}

// TestAnExcerptKeepsWhatIsNotUTF8 is a page in another encoding: each byte that is not UTF-8 is shown
// as U+FFFD, and the rest of the excerpt is kept.
func TestAnExcerptKeepsWhatIsNotUTF8(t *testing.T) {
	t.Parallel()
	_, err := answering(502, nil, "Bad \xe9 gateway "+strings.Repeat("x", 300)).Call(context.Background(), "ping", nil, Credential{})
	if err == nil || !strings.HasPrefix(err.Message, "Bad Gateway: Bad � gateway xxx") || !strings.HasSuffix(err.Message, "x...") {
		t.Fatalf("error = %+v", err)
	}
}

func TestFailuresOfTheExchange(t *testing.T) {
	t.Parallel()
	longPage := "<html>x" + strings.Repeat("é", 150) + "</html>" // cut inside a character
	cases := map[string]struct {
		client  *Client
		call    func(*Client) *Error
		code    string
		message string
		status  int
		known   bool
	}{
		"server error body": {
			client: answering(400, http.Header{"Retry-After": {"30"}}, `{"error":{"code":"PROTOCOL_VERSION_UNSUPPORTED","message":"This server speaks MCP"}}`),
			code:   "PROTOCOL_VERSION_UNSUPPORTED", message: "This server speaks MCP", status: 400, known: true,
		},
		"edge challenge": {
			client: answering(403, http.Header{"Cf-Mitigated": {"challenge"}}, "<html>Just a moment...</html>"),
			code:   "EDGE_CHALLENGE", message: "challenged this request", status: 403, known: true,
		},
		"html page": {
			client: answering(502, nil, longPage),
			code:   "HTTP_502", message: "Bad Gateway: <html>xé", status: 502, known: false,
		},
		"empty body": {
			client: answering(404, nil, "  "),
			code:   "HTTP_404", message: "Not Found", status: 404, known: true,
		},
		"not json-rpc": {
			client: answering(200, nil, `{"jsonrpc":"1.0"}`),
			code:   "INVALID_RESPONSE", message: "not a JSON-RPC reply", status: 200, known: false,
		},
		"not json": {
			client: answering(200, nil, `<html>`),
			code:   "INVALID_RESPONSE", message: "<html>", status: 200, known: false,
		},
		"json-rpc error": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found"}}`),
			code:   "JSONRPC_-32601", message: "Method not found", status: 200, known: true,
		},
		"json-rpc invalid params": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"Invalid params"}}`),
			code:   "JSONRPC_-32602", message: "Invalid params", status: 200, known: true,
		},
		"json-rpc internal error": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"Internal error"}}`),
			code:   "JSONRPC_-32603", message: "Internal error", status: 200, known: false,
		},
		// A server-defined error may come after a method has done part of its work.
		"json-rpc server error": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"Publication failed"}}`),
			code:   "JSONRPC_-32001", message: "Publication failed", status: 200, known: false,
		},
		// Accepted is not refused: the request may be carried out after the answer.
		"accepted": {
			client: answering(202, nil, ""),
			code:   "HTTP_202", message: "Accepted", status: 202, known: false,
		},
		"redirect": {
			client: answering(307, nil, ""),
			code:   "HTTP_307", message: "Temporary Redirect", status: 307, known: true,
		},
		"events without this reply": {
			client: answering(200, http.Header{"Content-Type": {"text/event-stream"}}, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{}}\n\n"),
			code:   "INVALID_RESPONSE", message: "event: message", status: 200, known: false,
		},
		"another request's reply": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":2,"result":{}}`),
			code:   "INVALID_RESPONSE", message: "no result", status: 200, known: false,
		},
		"too large": {
			client: answering(200, nil, strings.Repeat(" ", MaxResponseBytes+1)),
			code:   "RESPONSE_TOO_LARGE", message: "8 MiB", status: 200, known: false,
		},
		"cut off": {
			client: &Client{Endpoint: "https://maps.example/mcp", HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(io.MultiReader(strings.NewReader("{"), failingReader{}))}, nil
			})}},
			code: "TRANSPORT", message: "cut off", status: 200, known: false,
		},
		"unreachable": {
			client: &Client{Endpoint: "https://maps.example/mcp", HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			})}},
			code: "TRANSPORT", message: "connection refused", known: false,
		},
		"bad endpoint": {
			client: &Client{Endpoint: "https://maps.example/\x7f", HTTP: http.DefaultClient},
			code:   "INVALID_URL", message: "invalid", known: true,
		},
		"unencodable params": {
			client: answering(200, nil, ""),
			call: func(c *Client) *Error {
				_, err := c.Call(context.Background(), "ping", map[string]any{"x": make(chan int)}, Credential{})
				return err
			},
			code: "INVALID_ARGUMENTS", message: "unsupported type", known: true,
		},
		"malformed tool result": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":[]}`),
			code:   "INVALID_RESPONSE", message: "malformed", status: 200, known: false,
		},
		"tool result without content": {
			client: answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":null,"content":[{"type":"text","text":"done"}]}}`),
			code:   "INVALID_RESPONSE", message: "no structured content", status: 200, known: false,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			call := tc.call
			if call == nil {
				call = func(c *Client) *Error {
					_, err := c.CallTool(context.Background(), "list_maps", map[string]any{}, Bearer("k"))
					return err
				}
			}
			err := call(tc.client)
			if err == nil {
				t.Fatal("no error")
			}
			if err.Code != tc.code || !strings.Contains(err.Message, tc.message) || err.Status != tc.status || err.OutcomeKnown() != tc.known {
				t.Fatalf("error = %+v (known %v), want %s %q %d known %v", err, err.OutcomeKnown(), tc.code, tc.message, tc.status, tc.known)
			}
			if !strings.HasPrefix(err.Error(), tc.code+": ") {
				t.Fatalf("Error() = %q", err.Error())
			}
		})
	}
}

func TestCallReadsTheReplyAmongServerSentEvents(t *testing.T) {
	t.Parallel()
	body := ": a comment\r\n\r\nevent: message\r\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\r\n\r\n" +
		"event: message\r\ndata: {\"jsonrpc\":\"2.0\",\r\ndata: \"id\":1,\"result\":{\"structuredContent\":{\"maps\":[]}}}\r\n\r\n"
	client := answering(200, http.Header{"Content-Type": {"Text/Event-Stream; charset=utf-8"}}, body)
	result, err := client.CallTool(context.Background(), "list_maps", nil, Bearer("k"))
	if err != nil || string(result.Structured) != `{"maps":[]}` {
		t.Fatalf("CallTool = %s, %v", result.Structured, err)
	}
}

// TestCallReadsAReplyInOneDataLine is the usual stream: the reply alone, in one line, with no CR.
func TestCallReadsAReplyInOneDataLine(t *testing.T) {
	t.Parallel()
	body := "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"structuredContent\":{\"id\":\"m1\"}}}\n\n"
	result, err := answering(200, http.Header{"Content-Type": {"text/event-stream"}}, body).CallTool(context.Background(), "get_map", nil, Bearer("k"))
	if err != nil || string(result.Structured) != `{"id":"m1"}` {
		t.Fatalf("CallTool = %s, %v", result.Structured, err)
	}
}

// TestASecretIsRedactedBeforeTheBodyIsCut is a key that an error body echoes where the excerpt ends:
// cut first, only part of it would be left, and no later redaction could recognise it.
func TestASecretIsRedactedBeforeTheBodyIsCut(t *testing.T) {
	t.Parallel()
	key := "sh_agent_" + strings.Repeat("A", 43)
	client := answering(502, nil, strings.Repeat("x", 180)+" "+key+" and more")
	client.Redact = func(text string) string { return strings.ReplaceAll(text, key, "[REDACTED]") }
	_, err := client.Call(context.Background(), "ping", nil, Bearer(key))
	if err == nil || strings.Contains(err.Message, "sh_agent_AAAA") || !strings.Contains(err.Message, "[REDACTED]") {
		t.Fatalf("error = %+v", err)
	}
}

// expiring is a context whose deadline passes when its cancel function is called, so a test can
// let a deadline pass at a chosen moment rather than race a timer.
type expiring struct{ context.Context }

func (e expiring) Err() error {
	if e.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

// TestATimeoutWhileTheAnswerArrivesIsATimeout lets the deadline pass only once the status and
// headers have arrived and the body has stalled, however long the connection took.
func TestATimeoutWhileTheAnswerArrivesIsATimeout(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "{")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer server.Close()
	defer close(release)
	base, expire := context.WithCancel(context.Background())
	defer expire()
	ctx := expiring{base}
	transport := server.Client().Transport
	client := &Client{Endpoint: server.URL + "/mcp", HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		resp, err := transport.RoundTrip(r)
		expire()
		return resp, err
	})}}
	_, err := client.Call(ctx, "ping", nil, Credential{})
	if err == nil || err.Code != "TIMEOUT" || err.Status != 200 || err.OutcomeKnown() {
		t.Fatalf("error = %+v", err)
	}
}

// TestAnErrorBodySaysWhetherTheServiceSentIt: the service writes its refusals as a JSON object with an
// error, a code and message or a sentence; anything else came from something in between.
func TestAnErrorBodySaysWhetherTheServiceSentIt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		body        string
		code        string
		message     string
		fromService bool
	}{
		"refusal":    {`{"error":{"code":"API_KEY_INVALID","message":"Unknown key"}}`, "API_KEY_INVALID", "Unknown key", true},
		"sentence":   {`{"error":"Authentication is unavailable"}`, "HTTP_401", "Unauthorized: Authentication is unavailable", true},
		"blank":      {`{"error":" "}`, "HTTP_401", `Unauthorized: {"error":" "}`, false},
		"no code":    {`{"error":{"message":"No"}}`, "HTTP_401", `Unauthorized: {"error":{"message":"No"}}`, false},
		"other JSON": {`{"message":"Unauthorized"}`, "HTTP_401", `Unauthorized: {"message":"Unauthorized"}`, false},
		"page":       {"<html>401</html>", "HTTP_401", "Unauthorized: <html>401</html>", false},
		"nothing":    {"", "HTTP_401", "Unauthorized", false},
	}
	for name, tc := range cases {
		_, err := answering(401, nil, tc.body).Call(context.Background(), "ping", nil, Bearer("k"))
		if err == nil || err.Code != tc.code || err.Message != tc.message || err.FromService != tc.fromService {
			t.Errorf("%s: error = %+v", name, err)
		}
	}
}

func TestRetryAfterIsKept(t *testing.T) {
	t.Parallel()
	_, err := answering(429, http.Header{"Retry-After": {"120"}}, "").Call(context.Background(), "ping", nil, Credential{})
	if err == nil || err.Code != "HTTP_429" || err.RetryAfter != "120" {
		t.Fatalf("error = %+v", err)
	}
}

func TestTimeoutSaysTheOutcomeIsUnknown(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	client := &Client{Endpoint: server.URL + "/mcp", HTTP: server.Client()}
	_, err := client.Call(ctx, "ping", nil, Credential{})
	if err == nil || err.Code != "TIMEOUT" || err.OutcomeKnown() {
		t.Fatalf("error = %+v", err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// TestAServersMessageIsBounded: a message given with an error, by the service or anything that
// answers in its place, is cut short once its secrets are out, so it cannot flood standard error.
func TestAServersMessageIsBounded(t *testing.T) {
	t.Parallel()
	key := "sh_agent_" + strings.Repeat("A", 43)
	long := strings.Repeat("é", MaxMessageBytes) + key
	for name, client := range map[string]*Client{
		"http error":     answering(400, nil, `{"error":{"code":"BAD","message":"`+strings.Repeat("x", MaxMessageBytes-20)+key+`"}}`),
		"json-rpc error": answering(200, nil, `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"`+long+`"}}`),
		"long code":      answering(400, nil, `{"error":{"code":"`+strings.Repeat("C", 2*MaxMessageBytes)+`","message":"m"}}`),
	} {
		client.Redact = func(text string) string { return strings.ReplaceAll(text, key, "[REDACTED]") }
		_, err := client.Call(context.Background(), "ping", nil, Credential{})
		if err == nil || len(err.Message) > MaxMessageBytes+3 || len(err.Code) > MaxMessageBytes+3 || strings.Contains(err.Message, "sh_agent_A") {
			t.Fatalf("%s: error = %+v", name, err)
		}
		if name == "http error" && !strings.HasSuffix(err.Message, "[REDACTED]") {
			t.Fatalf("%s: message = %q", name, err.Message)
		}
		if name == "json-rpc error" && (!strings.HasSuffix(err.Message, "...") || !utf8.ValidString(err.Message)) {
			t.Fatalf("%s: message = %q", name, err.Message)
		}
	}
}

// TestACredentialIsOneHeader: a token goes as a bearer header, an agent session as its own header and
// no Authorization, and nothing as neither.
func TestACredentialIsOneHeader(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		credential           Credential
		authorization, agent string
	}{
		{Bearer("sh_x"), "Bearer sh_x", ""},
		{Session("ses_x"), "", "ses_x"},
		{Credential{}, "", ""},
	} {
		client := &Client{Endpoint: "https://mcp.example/maps", HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != tc.authorization || r.Header.Get(SessionHeader) != tc.agent {
				t.Errorf("%+v sent Authorization %q and %s %q", tc.credential, r.Header.Get("Authorization"), SessionHeader, r.Header.Get(SessionHeader))
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{}}`))}, nil
		})}}
		if _, err := client.Call(context.Background(), "ping", nil, tc.credential); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAProposalIsNotAFailure: a 202 naming its pending_action is the product's answer, a proposal
// that waits for a person, and so is a tool result that says it is waiting. A pre-approved one says
// applied, and is an ordinary answer.
func TestAProposalIsNotAFailure(t *testing.T) {
	t.Parallel()
	const pending = `{"pending_action":"pa_1","status":"waiting","digest":"d","expires_at":"2026-12-24T00:00:00Z","link":"https://dash.snaphop.ai/w/ws_1/pending-actions/jobrobot/pa_1"}`
	header := http.Header{}
	header.Set(CorrelationHeader, "c-1")
	result, err := answering(202, header, pending).CallTool(context.Background(), "publish_site", nil, Bearer("k"))
	if err != nil || !result.Proposed || result.IsError || string(result.Structured) != pending || result.CorrelationID != "c-1" {
		t.Fatalf("CallTool = %+v, %v", result, err)
	}
	for body, proposed := range map[string]bool{
		`{"structuredContent":` + pending + `}`:                                             true,
		`{"structuredContent":{"pending_action":"pa_1","status":"applied"}}`:                false,
		`{"structuredContent":{"status":"waiting"}}`:                                        false,
		`{"isError":true,"structuredContent":{"pending_action":"pa_1","status":"waiting"}}`: false,
	} {
		result, err := answering(200, nil, `{"jsonrpc":"2.0","id":1,"result":`+body+`}`).CallTool(context.Background(), "publish_site", nil, Bearer("k"))
		if err != nil || result.Proposed != proposed {
			t.Fatalf("%s: Proposed = %v, %v", body, result.Proposed, err)
		}
	}
	// A 202 that names no pending action is what it always was: an answer that may come to anything.
	if _, err := answering(202, nil, `{"status":"waiting"}`).CallTool(context.Background(), "publish_site", nil, Bearer("k")); err == nil || err.Code != "HTTP_202" {
		t.Fatalf("a 202 without a pending action = %v", err)
	}
}

func TestAServicesErrorObjectIsKept(t *testing.T) {
	t.Parallel()
	_, err := answering(403, nil, `{"error":{"code":"PERSON_REQUIRED","message":"Only a person","reason":"billing"}}`).Call(context.Background(), "ping", nil, Bearer("k"))
	if err == nil || err.Code != "PERSON_REQUIRED" || !err.FromService || !strings.Contains(string(err.Body), `"reason":"billing"`) {
		t.Fatalf("error = %+v", err)
	}
}
