// Package mcp is a client for the MCP servers of SnapHop's products behind the control plane, at
// https://mcp.snaphop.ai/<product>: MCP's Streamable HTTP transport, spoken statelessly with JSON
// responses, as those servers speak it. Every call is one JSON-RPC request in one POST, answered with
// one JSON body; there is no session. An answer the transport allows as server-sent events is read
// too, for the reply to this request.
package mcp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ProtocolVersion is the MCP revision the client speaks, the server's own default.
const ProtocolVersion = "2025-06-18"

// MaxResponseBytes bounds how much of an answer is read.
const MaxResponseBytes = 8 << 20

// MaxMessageBytes bounds a message the server gives with an error, as it is reported.
const MaxMessageBytes = 1000

// excerptBytes bounds the start of a body quoted in an error message.
const excerptBytes = 200

// CorrelationHeader is the header in which SnapHop's control plane names a request, for a report.
const CorrelationHeader = "X-SnapHop-Correlation-Id"

// codeShape is an error given as a bare code, such as the ASSERTION_EXPIRED a product behind the control
// plane answers when it refuses the control plane's assertion.
var codeShape = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,63}$`)

// Credential is what a request carries to say who sends it: one header and its value. The zero
// Credential sends nothing.
type Credential struct {
	Header string
	Value  string
}

// Bearer is a token sent as an Authorization bearer header.
func Bearer(token string) Credential {
	return Credential{Header: "Authorization", Value: "Bearer " + token}
}

// SessionHeader is the header an agent on a contained VM sends in place of a token, for the host's
// proxy to replace with one (control plane ADR 0066).
const SessionHeader = "SnapHop-Agent-Session"

// Session is an agent session sent to the host's proxy, which adds the token itself.
func Session(id string) Credential { return Credential{Header: SessionHeader, Value: id} }

// Client calls one MCP endpoint.
type Client struct {
	// Endpoint is the server's MCP address, such as https://mcp.snaphop.ai/maps.
	Endpoint string
	// HTTP sends the requests. It should follow no redirects.
	HTTP *http.Client
	// UserAgent names the client to the server.
	UserAgent string
	// Redact, when set, takes secrets out of text from an answer before it is shortened for an error
	// message, where cutting a secret short would leave part of it for any later redaction to miss.
	Redact func(string) string
}

// ToolResult is a tool's answer: the structured content, and whether the tool refused or proposed.
type ToolResult struct {
	Structured json.RawMessage
	IsError    bool
	// Proposed says the answer is a proposal waiting for a person to confirm it on dash: a 202 with a
	// pending_action, whose body is Structured, or a result that says it is waiting.
	Proposed bool
	// CorrelationID is the answer's X-SnapHop-Correlation-Id, when it had one.
	CorrelationID string
}

// Error is a failure of the exchange itself, as opposed to a tool's refusal. Unless OutcomeKnown
// says otherwise, the request may or may not have been carried out.
type Error struct {
	// Code names the failure: TRANSPORT, TIMEOUT, HTTP_<status>, a JSON-RPC error, or the code the
	// server put in an HTTP error body.
	Code    string `json:"code"`
	Message string `json:"message"`
	// Status is the HTTP status, when an answer arrived.
	Status int `json:"status,omitempty"`
	// RetryAfter is the answer's Retry-After header, when it had one.
	RetryAfter string `json:"retryAfter,omitempty"`
	// CorrelationID is the answer's X-SnapHop-Correlation-Id, when it had one.
	CorrelationID string `json:"correlationId,omitempty"`
	// Reason is an error the service gave as a bare code, such as ASSERTION_EXPIRED, rather than a sentence.
	Reason string `json:"-"`
	// FromService says an HTTP error's body was a JSON object with an error, as the service writes its
	// own refusals, rather than a page or nothing from something between here and the service.
	FromService bool `json:"-"`
	// Body is the service's error object, when FromService and it was an object, such as a
	// PERSON_REQUIRED refusal with its reason.
	Body json.RawMessage `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// OutcomeKnown is true when the request was not carried out: it was never sent, or the server
// refused it with an HTTP error from 300 to 499, or with a JSON-RPC error that comes before any
// method runs. It is false when it may have been carried out unseen: no answer, an answer from a
// gateway or a failing server, any other success status, a JSON-RPC error a method may raise after
// doing part of its work, or a successful answer this client could not read.
func (e *Error) OutcomeKnown() bool {
	switch {
	case e.Code == "TIMEOUT" || e.Code == "TRANSPORT":
		return false
	case e.Status == 0:
		// Never sent.
		return true
	case e.Status == http.StatusOK:
		return refusedBeforeRunning[e.Code]
	case e.FromService && refusedBeforeForwarding[e.Code]:
		return true
	default:
		return e.Status >= 300 && e.Status < 500
	}
}

// refusedBeforeForwarding are the control plane's refusals, with 503, of a request it never forwarded to
// the product: it could not sign the request, or the product had no room for it.
var refusedBeforeForwarding = map[string]bool{
	"SIGNING_UNAVAILABLE": true,
	"UPSTREAM_BUSY":       true,
}

// refusedBeforeRunning are the JSON-RPC errors a server raises before any method runs: the request
// could not be parsed or was not valid, the method does not exist, or its parameters are wrong.
var refusedBeforeRunning = map[string]bool{
	"JSONRPC_-32700": true,
	"JSONRPC_-32600": true,
	"JSONRPC_-32601": true,
	"JSONRPC_-32602": true,
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Call sends one JSON-RPC request with the credential and returns its result.
func (c *Client) Call(ctx context.Context, method string, params any, credential Credential) (json.RawMessage, *Error) {
	result, failure := c.call(ctx, method, params, credential)
	return result.body, failure
}

// outcome is what an exchange brought back: the JSON-RPC result, or a proposal's body, and the
// answer's correlation id.
type outcome struct {
	body        json.RawMessage
	proposed    bool
	correlation string
}

// call is Call, which also returns the answer's correlation id and whether it was a proposal.
func (c *Client) call(ctx context.Context, method string, params any, credential Credential) (outcome, *Error) {
	result, failure := c.exchange(ctx, method, params, credential)
	if failure != nil && failure.CorrelationID == "" {
		failure.CorrelationID = result.correlation
	}
	return result, failure
}

func (c *Client) exchange(ctx context.Context, method string, params any, credential Credential) (outcome, *Error) {
	var correlation string
	body, err := json.Marshal(request{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return outcome{correlation: correlation}, &Error{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return outcome{correlation: correlation}, &Error{Code: "INVALID_URL", Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	req.Header.Set("User-Agent", c.UserAgent)
	if credential.Header != "" {
		req.Header.Set(credential.Header, credential.Value)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return outcome{correlation: correlation}, timedOut(0)
		}
		if handshakeRefused(err) {
			// No request is sent before the handshake ends, so none was.
			return outcome{correlation: correlation}, &Error{Code: "TLS_REFUSED", Message: err.Error()}
		}
		return outcome{correlation: correlation}, &Error{Code: "TRANSPORT", Message: err.Error()}
	}
	defer resp.Body.Close()
	correlation = c.shorten(resp.Header.Get(CorrelationHeader), excerptBytes)
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return outcome{correlation: correlation}, timedOut(resp.StatusCode)
		}
		return outcome{correlation: correlation}, &Error{Code: "TRANSPORT", Message: "The answer was cut off: " + err.Error(), Status: resp.StatusCode}
	}
	if len(data) > MaxResponseBytes {
		return outcome{correlation: correlation}, &Error{Code: "RESPONSE_TOO_LARGE", Message: "The answer exceeded 8 MiB.", Status: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusAccepted && proposal(data) {
		return outcome{body: data, proposed: true, correlation: correlation}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return outcome{correlation: correlation}, c.httpError(resp, data)
	}
	if mediaType(resp) == "text/event-stream" {
		data = eventFor(data)
	}
	var answer reply
	if err := json.Unmarshal(data, &answer); err != nil || answer.JSONRPC != "2.0" {
		return outcome{correlation: correlation}, &Error{Code: "INVALID_RESPONSE", Message: "The server's answer is not a JSON-RPC reply: " + c.excerpt(data), Status: resp.StatusCode}
	}
	if answer.Error != nil {
		return outcome{correlation: correlation}, &Error{Code: fmt.Sprintf("JSONRPC_%d", answer.Error.Code), Message: c.message(answer.Error.Message), Status: resp.StatusCode}
	}
	if string(answer.ID) != "1" || len(answer.Result) == 0 {
		return outcome{correlation: correlation}, &Error{Code: "INVALID_RESPONSE", Message: "The server's reply has no result for this request.", Status: resp.StatusCode}
	}
	return outcome{body: answer.Result, correlation: correlation}, nil
}

// ErrClassicalExchange is a TLS connection that settled on a key exchange other than the hybrid
// post-quantum one the client requires: its VerifyConnection returns it.
var ErrClassicalExchange = errors.New("the server did not use the hybrid post-quantum key exchange X25519MLKEM768, which this program requires")

// handshakeRefused says whether a request failed in its TLS handshake, before anything was sent: the
// server could not agree to what the client requires, or its certificate was not trusted.
func handshakeRefused(err error) bool {
	var verify *tls.CertificateVerificationError
	var remote *net.OpError
	switch {
	case errors.Is(err, ErrClassicalExchange), errors.As(err, &verify):
		return true
	case errors.As(err, &remote) && remote.Op == "remote error":
		// The server's alert that it has no version or group in common with this client.
		return refusingAlerts[remote.Err.Error()]
	}
	return false
}

// refusingAlerts are the TLS alerts a server sends when it cannot agree to the client's version or key
// exchange, as crypto/tls words them.
var refusingAlerts = map[string]bool{
	"tls: handshake failure":              true,
	"tls: protocol version not supported": true,
	"tls: insufficient security level":    true,
}

// proposal says whether a 202's body is a proposal: a JSON object naming its pending_action (contract
// pending-actions.md of snaphop-control-plane).
func proposal(data []byte) bool {
	var body struct {
		PendingAction string `json:"pending_action"`
	}
	return json.Unmarshal(data, &body) == nil && body.PendingAction != ""
}

// waiting says whether a tool's result is a proposal that waits for a person: it names its
// pending_action and its status is waiting. A pre-approved one says applied, and is done.
func waiting(structured json.RawMessage) bool {
	var body struct {
		Status string `json:"status"`
	}
	return proposal(structured) && json.Unmarshal(structured, &body) == nil && body.Status == "waiting"
}

// CallTool calls one tool with its arguments.
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]any, credential Credential) (ToolResult, *Error) {
	answer, failure := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments}, credential)
	if failure != nil {
		return ToolResult{}, failure
	}
	result, correlation := answer.body, answer.correlation
	if answer.proposed {
		return ToolResult{Structured: result, Proposed: true, CorrelationID: correlation}, nil
	}
	var decoded struct {
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil {
		return ToolResult{}, &Error{Code: "INVALID_RESPONSE", Message: "The tool's result is malformed: " + err.Error(), Status: http.StatusOK, CorrelationID: correlation}
	}
	structured := decoded.Structured
	if len(structured) == 0 || string(structured) == "null" {
		// A server that sends only text: its text is the structured content, when it is JSON.
		for _, part := range decoded.Content {
			if part.Type == "text" && json.Valid([]byte(part.Text)) {
				structured = json.RawMessage(part.Text)
				break
			}
		}
	}
	if (len(structured) == 0 || string(structured) == "null") && decoded.IsError {
		// A refusal in words alone: its text, as a JSON string, is what the tool said.
		var text []string
		for _, part := range decoded.Content {
			if part.Type == "text" {
				text = append(text, part.Text)
			}
		}
		structured, _ = json.Marshal(strings.Join(text, "\n"))
	}
	if len(structured) == 0 || string(structured) == "null" {
		return ToolResult{}, &Error{Code: "INVALID_RESPONSE", Message: "The tool's result carries no structured content.", Status: http.StatusOK, CorrelationID: correlation}
	}
	return ToolResult{Structured: structured, IsError: decoded.IsError, Proposed: !decoded.IsError && waiting(structured), CorrelationID: correlation}, nil
}

func timedOut(status int) *Error {
	return &Error{Code: "TIMEOUT", Message: "No whole answer arrived in time; the request may still have been carried out.", Status: status}
}

func mediaType(resp *http.Response) string {
	value, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	return strings.ToLower(strings.TrimSpace(value))
}

// eventFor finds the reply to this request among server-sent events: the data of the first event
// that is a JSON-RPC message with this request's id. Without one, the body is returned as it came.
// The events are read in place, as slices of the body, which may be large: a reply in one data line
// is returned without a copy.
func eventFor(data []byte) []byte {
	text := data
	if bytes.Contains(text, []byte("\r\n")) {
		text = bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))
	}
	for event := range bytes.SplitSeq(text, []byte("\n\n")) {
		var lines [][]byte
		for line := range bytes.SplitSeq(event, []byte("\n")) {
			if value, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				lines = append(lines, bytes.TrimPrefix(value, []byte(" ")))
			}
		}
		message := bytes.Join(lines, []byte("\n"))
		if len(lines) == 1 {
			message = lines[0]
		}
		var probe struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(message, &probe) == nil && string(probe.ID) == "1" {
			return message
		}
	}
	return data
}

// httpError describes an answer other than 200: the server's own error body when it sent one,
// and otherwise the status. An edge's bot challenge is named, since an agent can do nothing about
// it but report it. FromService says the body had the shape of the service's own errors.
func (c *Client) httpError(resp *http.Response, data []byte) *Error {
	failure := &Error{
		Code:       fmt.Sprintf("HTTP_%d", resp.StatusCode),
		Message:    http.StatusText(resp.StatusCode),
		Status:     resp.StatusCode,
		RetryAfter: resp.Header.Get("Retry-After"),
	}
	// The service's error is an object with a code, or, from its security chain, a sentence.
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	var refusal struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	var sentence string
	switch {
	case strings.EqualFold(resp.Header.Get("cf-mitigated"), "challenge"):
		failure.Code = "EDGE_CHALLENGE"
		failure.Message = "The edge in front of the service challenged this request as automated traffic, so it never reached the service."
	case json.Unmarshal(data, &body) == nil && json.Unmarshal(body.Error, &refusal) == nil && refusal.Code != "":
		failure.Code, failure.Message, failure.FromService, failure.Body = c.message(refusal.Code), c.message(refusal.Message), true, body.Error
	case json.Unmarshal(body.Error, &sentence) == nil && strings.TrimSpace(sentence) != "":
		failure.Message += ": " + c.excerpt([]byte(sentence))
		failure.FromService = true
		if codeShape.MatchString(strings.TrimSpace(sentence)) {
			failure.Reason = strings.TrimSpace(sentence)
		}
	case len(bytes.TrimSpace(data)) > 0:
		failure.Message += ": " + c.excerpt(data)
	}
	return failure
}

// excerpt is the start of a body, on one line and without secrets, for an error message. Bytes that
// are not UTF-8, as in a page in another encoding, are each shown as U+FFFD.
func (c *Client) excerpt(data []byte) string {
	return c.shorten(strings.Join(strings.Fields(string(data)), " "), excerptBytes)
}

// message is a message the server gave, without secrets and no longer than MaxMessageBytes, so that
// whatever answers cannot flood the caller's standard error.
func (c *Client) message(text string) string {
	return c.shorten(text, MaxMessageBytes)
}

// shorten takes secrets out of text, then cuts it to at most limit bytes and a mark that it was cut.
// Secrets go first, since cutting one short would leave part of it for any later redaction to miss.
func (c *Client) shorten(text string, limit int) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if c.Redact != nil {
		text = c.Redact(text)
	}
	if len(text) > limit {
		text = text[:limit]
		// Only a character the cut split can be invalid now.
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		text += "..."
	}
	return text
}
