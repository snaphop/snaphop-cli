package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// request is one JSON-RPC request the fake service received.
type request struct {
	Method    string
	Tool      string
	Arguments map[string]any
	Params    map[string]any
	Auth      string
	// Raw is the arguments exactly as sent.
	Raw string
}

// answer is what the fake service sends back.
type answer struct {
	status int
	header http.Header
	body   string
}

func result(value any) answer {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": value})
	return answer{status: 200, body: string(data)}
}

func tool(structured any) answer {
	text, _ := json.Marshal(structured)
	return result(map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": structured})
}

func refusal(structured any) answer {
	return result(map[string]any{"isError": true, "structuredContent": structured})
}

// service is a fake SnapHop Maps MCP server.
type service struct {
	t        *testing.T
	server   *httptest.Server
	mu       sync.Mutex
	requests []request
	respond  func(request) answer
	// path is where the service serves MCP: /mcp, as a SnapHop Maps plane does, or a product's path, as
	// the control plane's MCP host does.
	path string
}

func newService(t *testing.T, respond func(request) answer) *service {
	t.Helper()
	return newServiceAt(t, "/mcp", respond)
}

// newServiceAt is a fake MCP server at path.
func newServiceAt(t *testing.T, path string, respond func(request) answer) *service {
	t.Helper()
	s := &service{t: t, respond: respond, path: path}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.server.Close)
	return s
}

func (s *service) handle(w http.ResponseWriter, r *http.Request) {
	var message struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	var raw struct {
		Params struct {
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	body, _ := io.ReadAll(r.Body)
	// No browser is involved, and the control plane refuses a request with an Origin.
	if r.Header.Get("Origin") != "" {
		s.t.Errorf("a request carried Origin %q", r.Header.Get("Origin"))
	}
	if r.URL.Path != s.path || json.Unmarshal(body, &message) != nil || json.Unmarshal(body, &raw) != nil {
		s.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}
	req := request{Method: message.Method, Params: message.Params, Auth: r.Header.Get("Authorization"), Raw: string(raw.Params.Arguments)}
	if message.Method == "tools/call" {
		req.Tool, _ = message.Params["name"].(string)
		req.Arguments, _ = message.Params["arguments"].(map[string]any)
	}
	s.mu.Lock()
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	a := s.respond(req)
	for name, values := range a.header {
		w.Header()[name] = values
	}
	w.WriteHeader(a.status)
	io.WriteString(w, a.body)
}

func (s *service) received() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.requests...)
}

func (s *service) only() request {
	s.t.Helper()
	requests := s.received()
	if len(requests) != 1 {
		s.t.Fatalf("service received %d requests, want 1: %+v", len(requests), requests)
	}
	return requests[0]
}

// harness runs the program the way a shell would, against a fake service, in a directory of its own.
type harness struct {
	t       *testing.T
	dir     string
	vars    map[string]string
	stdin   io.Reader
	homeDir func() (string, error)
	http    *http.Client
	// stdout, when set, takes standard output instead of the outcome.
	stdout io.Writer
}

func newHarness(t *testing.T, s *service) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{t: t, dir: dir, vars: map[string]string{}, stdin: strings.NewReader("")}
	if s != nil {
		h.vars["SNAPHOP_MAPS_URL"] = s.server.URL
	}
	h.homeDir = func() (string, error) { return filepath.Join(dir, "home"), nil }
	// Each harness gets its own connections, as Run's default client would in a
	// real process. Closing an httptest server also closes the idle connections of
	// http.DefaultTransport, which could break a parallel test's request.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	h.http = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return h
}

type outcome struct {
	code   int
	stdout string
	// stderr is standard error after its first line, the DEPRECATED warning every run writes first,
	// which run checks; deprecation is that line.
	stderr      string
	deprecation string
}

func (h *harness) run(args ...string) outcome {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	var out io.Writer = &stdout
	if h.stdout != nil {
		out = h.stdout
	}
	code := Run(context.Background(), Env{
		Args:    args,
		Stdin:   h.stdin,
		Stdout:  out,
		Stderr:  &stderr,
		Getenv:  func(name string) string { return h.vars[name] },
		HomeDir: h.homeDir,
		Dir:     h.dir,
		HTTP:    h.http,
		Version: "1.2.3",
	})
	first, rest, _ := strings.Cut(stderr.String(), "\n")
	if p := problem(h.t, first, "warning"); p.Code != "DEPRECATED" {
		h.t.Fatalf("the first line of standard error is %q, not the DEPRECATED warning", first)
	}
	return outcome{code: code, stdout: stdout.String(), stderr: rest, deprecation: first}
}

// file writes a file in the harness's directory and returns its path.
func (h *harness) file(name, content string) string {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return path
}

// problem decodes the error or warning on a line of standard error.
func problem(t *testing.T, line, key string) Problem {
	t.Helper()
	var document map[string]Problem
	if err := json.Unmarshal([]byte(line), &document); err != nil {
		t.Fatalf("stderr line %q: %v", line, err)
	}
	p, ok := document[key]
	if !ok {
		t.Fatalf("stderr line %q has no %s", line, key)
	}
	return p
}

// failure checks an outcome's exit status and the error it reported, and returns the error.
func (o outcome) failure(t *testing.T, code int, errorCode string) Problem {
	t.Helper()
	if o.code != code {
		t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", o.code, code, o.stdout, o.stderr)
	}
	lines := strings.Split(strings.TrimSpace(o.stderr), "\n")
	p := problem(t, lines[len(lines)-1], "error")
	if p.Code != errorCode {
		t.Fatalf("error code %q, want %q: %s", p.Code, errorCode, o.stderr)
	}
	return p
}

// success checks an outcome succeeded, with nothing but warnings on standard error, and decodes its
// standard output.
func (o outcome) success(t *testing.T) map[string]any {
	t.Helper()
	if o.code != exitOK {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", o.code, o.stdout, o.stderr)
	}
	for _, line := range strings.Split(strings.TrimSpace(o.stderr), "\n") {
		if line != "" {
			problem(t, line, "warning")
		}
	}
	return decode(t, o.stdout)
}

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(text), &document); err != nil {
		t.Fatalf("stdout %q: %v", text, err)
	}
	return document
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("stdin closed") }

// failingWriter is standard output whose reader has gone.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// never is a service that fails a test that reaches it.
func never(t *testing.T) func(request) answer {
	return func(r request) answer {
		t.Errorf("the service was reached: %+v", r)
		return answer{status: 500}
	}
}
