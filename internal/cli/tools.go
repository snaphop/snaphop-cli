package cli

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/snaphop/snaphop-cli/internal/mcp"
)

func runTool(inv *invocation) int {
	arguments, code, ok := inv.arguments()
	if !ok {
		return code
	}
	return inv.callTool(inv.cmd.Tool, inv.cmd.Destructive, arguments)
}

func runCall(inv *invocation) int {
	if len(inv.positional) == 0 {
		return inv.usage("MISSING_ARGUMENT", "call needs the tool's name.", "Run `snaphop "+inv.product.Slug+" tools` for their names.")
	}
	arguments, code, ok := inv.arguments()
	if !ok {
		return code
	}
	name := strings.ReplaceAll(inv.positional[0], "-", "_")
	known, _ := inv.product.tool(name)
	return inv.callTool(name, known.Destructive, arguments)
}

// callTool calls one tool and reports its answer. A tool its product calls destructive runs only with
// --yes, which guards against a slip and confirms nothing for a person (Stack ADR 0022, decision 7).
func (inv *invocation) callTool(tool string, destructive bool, arguments map[string]any) int {
	if destructive && !inv.on("yes") {
		return inv.usage("CONFIRMATION_REQUIRED", inv.product.Name+" calls "+tool+" destructive: it may not be undone.",
			"Ask the user first, and add --yes only once they have agreed. It confirms nothing on their behalf: the product still decides.")
	}
	credential, problem, code := inv.credential()
	if problem != nil {
		inv.report(*problem)
		return code
	}
	ctx, cancel := inv.deadline()
	defer cancel()
	result, failure := inv.client().CallTool(ctx, tool, arguments, credential)
	if failure != nil {
		return inv.transport(failure, tool)
	}
	if result.IsError {
		return inv.refused(result, tool)
	}
	if err := inv.writeAnswer(result.Structured); err != nil {
		hint := "The request was carried out, but its answer is lost. " + inv.lostHint(tool)
		if result.Proposed {
			hint = "It was proposed, but the answer with its link is lost. The person can find it on " + DashboardURL + " under Pending actions: do not propose it again."
		}
		return inv.unwritten(err, hint)
	}
	if result.Proposed {
		inv.warn(Problem{Code: "PROPOSED", Message: "Nothing is applied until a person confirms it on dash.",
			Hint: "Give the user the link in the answer, and do not repeat the request: it would propose it again.", CorrelationID: result.CorrelationID})
		return exitProposed
	}
	if inv.product.overlay.done != nil {
		return inv.product.overlay.done(inv, result.Structured)
	}
	return exitOK
}

// rpcCommand is a command that sends one MCP method and prints its result. It sends a credential when
// one is for this address, and otherwise none: a product behind the control plane then answers 401.
func rpcCommand(method string) func(*invocation) int {
	return func(inv *invocation) int {
		credential, problem, code := inv.credential()
		if problem != nil && !soft(problem) {
			inv.report(*problem)
			return code
		}
		var params any = map[string]any{}
		if method == "initialize" {
			params = map[string]any{
				"protocolVersion": mcp.ProtocolVersion,
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "snaphop-cli", "version": inv.env.Version},
			}
		}
		ctx, cancel := inv.deadline()
		defer cancel()
		result, failure := inv.client().Call(ctx, method, params, credential)
		if failure != nil {
			return inv.transport(failure, "")
		}
		return inv.answer(result)
	}
}

// transport reports a failed exchange, saying what repeating the request would do.
func (inv *invocation) transport(failure *mcp.Error, tool string) int {
	p := inv.product
	report := func(problem Problem, code int) int {
		problem.CorrelationID = failure.CorrelationID
		inv.report(problem)
		return code
	}
	// Only the control plane's own TOKEN_INVALID and TOKEN_REQUIRED are about the token. Any other 401,
	// such as a product's ASSERTION_EXPIRED, is the request's, not the token's (below).
	if failure.Status == http.StatusUnauthorized && failure.FromService && (failure.Code == "TOKEN_INVALID" || failure.Code == "TOKEN_REQUIRED") {
		problem := Problem{Code: failure.Code, Message: "The control plane asks for a token (" + failure.Message + ").", Hint: inv.tokenHint(), Status: failure.Status}
		if failure.Code == "TOKEN_INVALID" && inv.header {
			problem.Message = "The control plane refused the token: it is unknown, expired or revoked (" + failure.Message + ")."
			problem.Hint = "Ask the user for a new token for the workspace from " + DashboardURL + " (API tokens). " + inv.tokenHint()
		}
		return report(problem, exitRefused)
	}
	// Only a person may do this, in a dash session (Stack ADR 0013): a refusal, with the product's reason.
	if failure.Code == "PERSON_REQUIRED" && failure.FromService {
		return report(Problem{Code: failure.Code, Message: failure.Message, Status: failure.Status, Detail: failure.Body,
			Hint: personHint}, exitRefused)
	}
	// SnapHop Maps' own API and MCP server moved behind the control plane. No token is ever redirected,
	// so none is sent anywhere else: the answer says where to go.
	if failure.Code == "API_MOVED" && failure.FromService {
		detail, _ := json.Marshal(map[string]string{"mcpUrl": p.defaultEndpoint(), "tokens": DashboardURL})
		return report(Problem{
			Code:    "API_MOVED",
			Message: failure.Message,
			Hint: "The MCP server of " + p.Name + " is at " + p.defaultEndpoint() + ", and takes a SnapHop API token. Leave out --url, $SNAPHOP_MCP_URL " +
				"and $SNAPHOP_MAPS_URL. No SnapHop Maps API key works any more. " + inv.tokenHint(),
			Status: failure.Status,
			Detail: detail,
		}, exitRefused)
	}
	// The control plane refuses a token for another workspace, or one without the product's scopes, or one
	// whose workspace does not have the product.
	if (failure.Code == "SCOPE_DENIED" || failure.Code == "WORKSPACE_FORBIDDEN") && failure.FromService {
		return report(Problem{
			Code:    failure.Code,
			Message: failure.Message + ".",
			Hint: "Nothing was carried out. The token cannot reach " + p.Name + " in its workspace: it may lack the scopes this needs, or the " +
				"workspace may not have " + p.Name + ". Ask the user to check on " + DashboardURL + ", and for a token with " + or(p.overlay.scopes, "the scopes this needs") + ".",
			Status: failure.Status,
		}, exitRefused)
	}
	known := failure.OutcomeKnown()
	problem := Problem{Code: failure.Code, Message: failure.Message, Status: failure.Status, RetryAfter: failure.RetryAfter, OutcomeKnown: &known}
	switch {
	case !known:
		problem.Hint = inv.lostHint(tool)
		if failure.Code == "INVALID_RESPONSE" {
			problem.Hint += " The answer was not one this program can read: check that the address is the MCP server of " + p.Name + ", such as " + p.defaultEndpoint() + "."
		}
	case failure.Code == "TLS_REFUSED":
		problem.Hint = "Nothing was sent. The server, or a proxy in between, did not agree to TLS 1.3 with the hybrid post-quantum key exchange " +
			"X25519MLKEM768, or to a certificate this system trusts. This program requires both and has no way around it: report it to " +
			"SnapHop with the address, or use a network without such a proxy."
	case failure.Code == "EDGE_CHALLENGE":
		problem.Hint = "Repeating will not help. Report it to SnapHop at security@snaphop.com or through the repository's issues."
	case failure.Status == http.StatusTooManyRequests:
		problem.Hint = "Wait and try again later" + retryAfter(failure.RetryAfter) + "."
	case failure.Code == "SIGNING_UNAVAILABLE" || failure.Code == "UPSTREAM_BUSY":
		problem.Hint = "Nothing was carried out: the control plane did not pass the request on. Wait and try again shortly" + retryAfter(failure.RetryAfter) + "."
	case failure.Status == http.StatusUnauthorized && failure.FromService:
		// The control plane took the token, but the request was refused on its way to the product.
		if failure.Reason != "" {
			problem.Code = failure.Reason
		}
		problem.Hint = "Nothing was carried out, and the token may be good: the request was refused after the control plane took it. " +
			"Try again. If it repeats, report it to SnapHop with correlationId. Do not ask for a new token because of this answer."
	case failure.Status == http.StatusUnauthorized && inv.header:
		problem.Hint = "Something other than the control plane refused the request before it saw the token, so the token may be good. " +
			"Check the address and that no proxy in between asks for its own sign-in, then try again. " +
			"Do not ask for a new token because of this answer."
	case failure.Code == "PRODUCT_NOT_FOUND" || failure.Code == "NOT_FOUND":
		problem.Hint = "Nothing was carried out. The control plane has no " + p.Name + " at this address: leave out --url, or set it to " + p.defaultEndpoint() + "."
	default:
		problem.Hint = "Nothing was carried out. Check that the address is the MCP server of " + p.Name + ", such as " + p.defaultEndpoint() + "."
	}
	return report(problem, exitTransport)
}

// personHint is the next step when only a person may do what was asked.
const personHint = "Only a person can do this, signed in on " + DashboardURL + ". Tell the user what you were asked to do, " +
	"give them error.detail's reason, and ask them to do it there. No flag or token of this program can."

func retryAfter(value string) string {
	if value == "" {
		return ""
	}
	return ", after the " + value + " the service asked for"
}

// lostHint says what to do when a tool's answer never arrived or was lost. A tool this build does not
// know may change something, so it is not called safe to repeat.
func (inv *invocation) lostHint(tool string) string {
	if hint := inv.product.overlay.tools[tool].lost; hint != "" {
		return hint
	}
	if known, ok := inv.product.tool(tool); tool == "" || (ok && known.ReadOnly) {
		return "It is safe to repeat."
	}
	return "It may have been carried out. Unless the tool only reads, check what it does before repeating it."
}

// tokenHint is the next step when the product has no token to take.
func (inv *invocation) tokenHint() string {
	scopes := ""
	if inv.product.overlay.scopes != "" {
		scopes = ", with " + inv.product.overlay.scopes
	}
	return "Ask the user to create an API token for the workspace on " + DashboardURL + " (API tokens)" + scopes + ", and to set " +
		"$SNAPHOP_TOKEN to it, or to keep it with `snaphop auth login --with-token --workspace ws_...`, which reads it from standard " +
		"input. Never put it on a command line or in a file you show."
}

// refusalHints say what to do next about a refusal any product may give, by its code.
var refusalHints = map[string]string{
	"TOO_MANY_REQUESTS": "Wait and try again later.",
	"PERSON_REQUIRED":   personHint,
}

// refused reports a tool's refusal as the service gave it, every field included, with this program's
// next step for its code when it has one, and otherwise the service's own.
func (inv *invocation) refused(result mcp.ToolResult, tool string) int {
	structured := result.Structured
	var answer struct {
		Error map[string]json.RawMessage `json:"error"`
	}
	var code string
	if json.Unmarshal(structured, &answer) != nil || json.Unmarshal(answer.Error["code"], &code) != nil || code == "" {
		inv.report(Problem{Code: "REFUSED", Message: "The service refused the request.", Detail: structured, CorrelationID: result.CorrelationID})
		return exitRefused
	}
	hint := or(inv.product.overlay.refusals[code], refusalHints[code])
	switch _, known := inv.product.tool(tool); {
	case code == "UNKNOWN_TOOL" && known:
		hint = "This build has a command for " + tool + ", but " + inv.product.Name + " no longer serves it. Update snaphop: " +
			"`go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest`. `snaphop " + inv.product.Slug + " tools` lists what it serves now."
	case code == "UNKNOWN_TOOL":
		hint = "Run `snaphop " + inv.product.Slug + " tools` for the tools " + inv.product.Name + " has. Accounts, members, invitations and " +
			"API tokens are managed on " + DashboardURL + "."
	case code == "INVALID_ARGUMENTS":
		hint = "Run `snaphop " + inv.product.Slug + " tools` for the arguments each tool takes."
	}
	if hint != "" {
		answer.Error["hint"], _ = json.Marshal(hint)
	}
	if _, given := answer.Error["correlationId"]; !given && result.CorrelationID != "" {
		answer.Error["correlationId"], _ = json.Marshal(result.CorrelationID)
	}
	document, _ := json.Marshal(answer)
	inv.emit(document)
	return exitRefused
}
