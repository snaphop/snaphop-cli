// Package cli is the snaphop-maps command line: SnapHop Maps' MCP tools as commands for AI
// agents. Every command writes one JSON document to standard output on success, and one JSON
// error to standard error otherwise, with an exit status that says which kind of failure it was.
//
// 0.9.0 is its last release (ADR 0013): the snaphop command, from github.com/snaphop/snaphop-cli,
// replaces it, and every run says so on standard error.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/snaphop/snaphop-maps-cli/internal/mcp"
)

// DefaultURL is SnapHop Maps' MCP server behind SnapHop's control plane, where commands go unless
// --url or $SNAPHOP_MAPS_URL names another. It takes only a control plane API token, which decides
// the workspace (ADRs 0012 and 0013).
const DefaultURL = "https://mcp.snaphop.ai/maps"

// LegacyURL is SnapHop Maps' own address, which has answered only 410 API_MOVED to its MCP server
// since 2026-12-01. No command goes there.
const LegacyURL = "https://maps.snaphop.ai"

// DashboardURL is where people sign in to SnapHop, make API tokens and manage a workspace's members.
const DashboardURL = "https://dash.snaphop.ai"

// Successor is the module whose snaphop command replaces this program (Stack ADR 0022).
const Successor = "github.com/snaphop/snaphop-cli"

// DefaultTimeout is how long a command waits for an answer: a publication takes 5 to 10 seconds,
// and the service's guide asks for at least 30.
const DefaultTimeout = 60 * time.Second

// maxInputBytes bounds a JSON argument read from a file or standard input.
const maxInputBytes = 8 << 20

// errInputTooLarge is an input over maxInputBytes.
var errInputTooLarge = errors.New("larger than 8 MiB")

// minRedacted is the shortest secret taken out of standard error. No real token is shorter, and a
// shorter value would also match ordinary text.
const minRedacted = 8

// keyShape is what a SnapHop secret looks like: a control plane API token, sh_, an 8-character
// prefix, _ and a 43-character secret, or enough of its secret to matter, or an old SnapHop Maps
// API key, sh_agent_ and 43 more. A secret this run was never told of, such as one typed where a
// command's name goes, is still taken out of standard error.
var keyShape = regexp.MustCompile(`sh_[a-z]+_[A-Za-z0-9_-]{8,}|sh_[A-Za-z0-9_-]{8}_[A-Za-z0-9_-]{8,}`)

// Env is everything a run reads from and writes to, so that tests can supply their own.
type Env struct {
	Args    []string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	HomeDir func() (string, error)
	// Dir is the working directory relative paths are read against; empty means the process's.
	Dir string
	// HTTP sends requests; nil means a client that follows no redirects.
	HTTP    *http.Client
	Version string
}

// Problem is a failure reported to the caller as {"error": Problem}.
type Problem struct {
	Code         string          `json:"code"`
	Message      string          `json:"message"`
	Fields       json.RawMessage `json:"fields,omitempty"`
	Hint         string          `json:"hint,omitempty"`
	Status       int             `json:"status,omitempty"`
	RetryAfter   string          `json:"retryAfter,omitempty"`
	OutcomeKnown *bool           `json:"outcomeKnown,omitempty"`
	// CorrelationID is the control plane's name for the request, to give in a report.
	CorrelationID string          `json:"correlationId,omitempty"`
	Detail        json.RawMessage `json:"detail,omitempty"`
}

type invocation struct {
	env        Env
	ctx        context.Context
	cmd        *command
	fs         *flag.FlagSet
	positional []string
	set        map[string]bool
	strings    map[string]*string
	switches   map[string]*bool
	pretty     bool
	service    string
	timeout    time.Duration
	stdinUsed  bool
	// source says where the token this run sends comes from: flag, token or none.
	source string
	// sent is the token this run sends, taken out of anything it writes to standard error; header says
	// whether it went as the Authorization header.
	sent   string
	header bool
}

// deprecation is the warning every run writes first (Stack ADR 0022, decision 2).
var deprecation = Problem{
	Code: "DEPRECATED",
	Message: "snaphop-maps is deprecated, and 0.9.0 is its last release. The snaphop command, from " + Successor +
		", replaces it: `snaphop maps COMMAND` will do what `snaphop-maps COMMAND` does.",
	Hint: "Keep using snaphop-maps until snaphop-cli is released, then install it with `go install " + Successor +
		"/cmd/snaphop@latest`. This warning changes no exit status.",
}

// Run runs one command line and returns its exit status.
func Run(ctx context.Context, env Env) int {
	if env.HTTP == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.DialContext = dialLocalhost(transport.DialContext)
		env.HTTP = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	(&invocation{env: env}).warn(deprecation.Code, deprecation.Message, deprecation.Hint)
	name, rest, stray := splitCommand(env.Args)
	if name == "" && stray != "" {
		return usage(env, "INVALID_FLAG", stray+" is not a flag of this program.",
			"Run `snaphop-maps help` for its commands and flags; give a command's own flags after its name.")
	}
	if name == "" {
		return (&invocation{env: env}).text(overview())
	}
	if stray != "" {
		// The value after an unknown flag was taken as the command's name, and may be a token.
		return usage(env, "INVALID_FLAG", stray+" is not a flag that can come before the command.",
			"Only --url, --api-key, --timeout and --pretty come before it; give the command's own flags after its name.")
	}
	cmd := lookup(name)
	if cmd == nil {
		return usage(env, "UNKNOWN_COMMAND", fmt.Sprintf("There is no command %q.", name),
			"Run `snaphop-maps schema` for every command as JSON, or `snaphop-maps help`.")
	}
	inv := &invocation{env: env, ctx: ctx, cmd: cmd}
	if code, ok := inv.parse(rest); !ok {
		return code
	}
	if cmd.run != nil {
		return cmd.run(inv)
	}
	return runTool(inv)
}

// splitCommand finds the command's name, which global flags may come before, and returns the rest of
// the line without it, and the first flag before it that is not a global one.
func splitCommand(args []string) (string, []string, string) {
	stray := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			return arg, append(append([]string{}, args[:i]...), args[i+1:]...), stray
		}
		given, _, hasValue := strings.Cut(arg, "=")
		name := strings.TrimLeft(given, "-")
		known := name == "h" || name == "help"
		for _, spec := range globalFlags {
			if spec.Name == name {
				known = true
				if spec.Kind != kindLocal && !hasValue {
					i++ // its value
				}
			}
		}
		if !known && stray == "" {
			stray = given
		}
	}
	return "", nil, stray
}

// lookup finds a command by its name, or by the name of the tool it calls.
func lookup(name string) *command {
	for _, cmd := range commands() {
		if cmd.Name == name || (cmd.Tool != "" && cmd.Tool == name) {
			return cmd
		}
	}
	return nil
}

// parse reads the command's flags, which may come before or after its positional argument.
func (inv *invocation) parse(args []string) (int, bool) {
	fs := flag.NewFlagSet(inv.cmd.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	inv.fs = fs
	inv.strings = map[string]*string{}
	inv.switches = map[string]*bool{}
	for _, spec := range inv.flags() {
		switch spec.Kind {
		case kindLocal, kindBool:
			inv.switches[spec.Name] = fs.Bool(spec.Name, false, spec.Description)
		default:
			inv.strings[spec.Name] = fs.String(spec.Name, "", spec.Description)
		}
	}
	for {
		before := args
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return inv.text(commandHelp(inv.cmd)), false
			}
			return inv.usage("INVALID_FLAG", err.Error(), "Run `snaphop-maps help "+inv.cmd.Name+"` for its flags."), false
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		// A switch takes its value after =: in `--publish false`, false is a positional argument.
		if value := strings.ToLower(args[0]); value == "true" || value == "false" {
			if name := inv.switchBefore(before, args); name != "" {
				return inv.usage("INVALID_FLAG", fmt.Sprintf("--%s takes its value after =, as --%s=%s.", name, name, value),
					"Write --"+name+"="+value+"; `--"+name+" "+value+"` would take "+value+" as the command's argument."), false
			}
		}
		inv.positional = append(inv.positional, args[0])
		args = args[1:]
	}
	inv.set = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { inv.set[f.Name] = true })
	inv.pretty = *inv.switches["pretty"]
	if inv.set["api-key"] {
		inv.warn("SECRET_ON_COMMAND_LINE", "--api-key puts the API token in shell history and in the list of processes, where other programs can read it.",
			"Set $SNAPHOP_TOKEN to the token instead. snaphop, which replaces this program, takes no secret on its command line.")
	}
	if len(inv.positional) > 1 || (len(inv.positional) == 1 && inv.cmd.Positional == "") {
		return inv.usage("UNEXPECTED_ARGUMENT", fmt.Sprintf("%s takes no argument %q.", inv.cmd.Name, inv.positional[len(inv.positional)-1]),
			"Run `snaphop-maps help "+inv.cmd.Name+"`."), false
	}
	if inv.cmd.offline {
		return exitOK, true
	}
	source, raw := "--url", *inv.strings["url"]
	if raw == "" {
		source, raw = "$SNAPHOP_MAPS_URL", inv.env.Getenv("SNAPHOP_MAPS_URL")
	}
	service, err := serviceURL(or(raw, DefaultURL), source)
	if err != nil {
		return inv.usage("INVALID_URL", err.Error(), "Give "+source+" as https://host/path, such as "+DefaultURL+", or leave it out."), false
	}
	if legacyHost(service) {
		return inv.usage("INVALID_URL", source+" names "+LegacyURL+", whose MCP server has answered only 410 API_MOVED since 2026-12-01. "+
			"SnapHop Maps' MCP server is "+DefaultURL+", behind the control plane.",
			"Leave out "+source+": commands go to "+DefaultURL+" by default, with $SNAPHOP_TOKEN holding an API token from "+DashboardURL+"."), false
	}
	inv.service = service
	inv.timeout = DefaultTimeout
	if raw := *inv.strings["timeout"]; raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			return inv.usage("INVALID_FLAG", fmt.Sprintf("--timeout %q is not a positive duration.", raw), "Give it as 60s or 2m."), false
		}
		inv.timeout = timeout
	}
	return exitOK, true
}

func (inv *invocation) flags() []flagSpec {
	return append(append([]flagSpec{}, globalFlags...), inv.cmd.Flags...)
}

// switchBefore names the switch that was the last flag parsed before rest, when it was given without
// a value. The words parsed are flags, and the values of those that take one: a value that happens to
// be a switch's name is not that switch.
func (inv *invocation) switchBefore(before, rest []string) string {
	parsed := before[:len(before)-len(rest)]
	last := ""
	for i := 0; i < len(parsed); i++ {
		name, _, hasValue := strings.Cut(strings.TrimLeft(parsed[i], "-"), "=")
		last = ""
		for _, spec := range inv.flags() {
			switch {
			case spec.Name != name || hasValue:
			case spec.Kind == kindBool || spec.Kind == kindLocal:
				last = name
			default:
				i++ // its value
			}
		}
	}
	return last
}

// or is value, or fallback when value is empty.
func or(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

// path is a path given on the command line or in the environment, read against the working directory.
func (inv *invocation) path(name string) string {
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(inv.env.Dir, name)
}

// serviceURL checks a service address and gives it one spelling: scheme and host in lower case,
// without the scheme's own port or a trailing slash, so that a token bound to it is sent to no
// other service. source names where the address was given.
func serviceURL(raw, source string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s %q is not a URL", source, raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (scheme != "https" && scheme != "http") {
		return "", fmt.Errorf("%s %q is not an http(s) address of a service, without credentials, query or fragment", source, raw)
	}
	if scheme == "http" && !loopback(u.Hostname()) {
		return "", fmt.Errorf("%s %q is plain http to another machine, which would send the API token unencrypted", source, raw)
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" && !(scheme == "https" && port == "443") && !(scheme == "http" && port == "80") {
		host += ":" + port
	}
	return scheme + "://" + strings.ToLower(host) + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// endpoint is the address of the service's MCP server. An address with a path, such as
// https://mcp.snaphop.ai/maps, is the MCP server itself; a bare address is a SnapHop Maps plane, such as a
// local one, which serves it at /mcp.
func (inv *invocation) endpoint() string {
	if u, _ := url.Parse(inv.service); u.Path != "" {
		return inv.service
	}
	return inv.service + "/mcp"
}

// legacyHost says whether an address is on SnapHop Maps' own host, whatever its case, port, path or
// trailing dot: that host serves SnapHop Maps' MCP server no longer, and takes no control plane token.
func legacyHost(service string) bool {
	u, err := url.Parse(service)
	legacy, _ := url.Parse(LegacyURL)
	return err == nil && strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") == legacy.Hostname()
}

// localhostAddresses are where localhost is, as RFC 6761 has it, whatever a resolver says.
var localhostAddresses = []string{"127.0.0.1", "::1"}

// dialLocalhost dials localhost at a loopback address, never where a hosts file or a resolver would
// send it, since plain http to localhost carries the key unencrypted. Other addresses are dialled as
// given.
func dialLocalhost(dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, "localhost") {
			return dial(ctx, network, address)
		}
		var conn net.Conn
		for _, ip := range localhostAddresses {
			if conn, err = dial(ctx, network, net.JoinHostPort(ip, port)); err == nil {
				break
			}
		}
		return conn, err
	}
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// arguments builds the tool's arguments: --args first, then every flag given, then the positional.
func (inv *invocation) arguments() (map[string]any, int, bool) {
	arguments := map[string]any{}
	if inv.set["args"] {
		value, code, ok := inv.readJSON("args", *inv.strings["args"])
		if !ok {
			return nil, code, false
		}
		object, isObject := value.(map[string]any)
		if !isObject {
			code := inv.usage("INVALID_JSON", "--args is not a JSON object.", `Give the tool's arguments as {"name": value, ...}.`)
			return nil, code, false
		}
		if given, ok := object["apiKey"]; ok {
			// Whatever it holds is taken out of standard error.
			inv.sent, _ = given.(string)
			code := inv.usage("API_KEY_ARGUMENT", "--args gives apiKey, which no tool of SnapHop Maps behind the control plane takes: "+
				"the API token goes only as an Authorization header. Nothing was sent.",
				"Leave apiKey out of --args, and set $SNAPHOP_TOKEN to the API token instead.")
			return nil, code, false
		}
		arguments = object
	}
	for _, spec := range inv.cmd.Flags {
		if spec.Argument == "" || !inv.set[spec.Name] {
			continue
		}
		switch spec.Kind {
		case kindBool:
			arguments[spec.Argument] = *inv.switches[spec.Name]
		case kindJSON:
			value, code, ok := inv.readJSON(spec.Name, *inv.strings[spec.Name])
			if !ok {
				return nil, code, false
			}
			arguments[spec.Argument] = value
		case kindInteger:
			raw := *inv.strings[spec.Name]
			number, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, inv.usage("INVALID_FLAG", fmt.Sprintf("--%s %q is not a whole number.", spec.Name, raw), "Give it as digits, such as 2."), false
			}
			arguments[spec.Argument] = number
		default:
			arguments[spec.Argument] = *inv.strings[spec.Name]
		}
	}
	for _, spec := range inv.cmd.Flags {
		if len(inv.positional) != 1 || spec.Argument != inv.cmd.Positional {
			continue
		}
		if value := *inv.strings[spec.Name]; inv.set[spec.Name] && value != inv.positional[0] {
			return nil, inv.usage("CONFLICTING_ARGUMENT", fmt.Sprintf("%s is given twice, as %q and as --%s %q.", spec.Argument, inv.positional[0], spec.Name, value),
				"Give it once, either first or with --"+spec.Name+"."), false
		}
		arguments[spec.Argument] = inv.positional[0]
	}
	for _, spec := range inv.cmd.Flags {
		if _, given := arguments[spec.Argument]; spec.Required && !given {
			return nil, inv.usage("MISSING_ARGUMENT", fmt.Sprintf("%s needs --%s.", inv.cmd.Name, spec.Name), "Run `snaphop-maps help "+inv.cmd.Name+"`."), false
		}
	}
	return arguments, exitOK, true
}

// readJSON reads one JSON value given inline, as @file, or as - for standard input.
func (inv *invocation) readJSON(flagName, raw string) (any, int, bool) {
	data := []byte(raw)
	source := "--" + flagName
	var err error
	switch {
	case raw == "-":
		if inv.stdinUsed {
			return nil, inv.usage("INVALID_FLAG", "Only one flag can read standard input.", "Give the others inline or as @file."), false
		}
		inv.stdinUsed = true
		source += " (standard input)"
		data, err = readLimited(inv.env.Stdin)
		if err != nil && !errors.Is(err, errInputTooLarge) {
			return nil, inv.fail("INPUT_UNREADABLE", "Cannot read standard input: "+err.Error(), "Give the JSON inline or as @file."), false
		}
	case strings.HasPrefix(raw, "@"):
		data, err = inv.readFile(raw[1:])
		source += " (" + raw[1:] + ")"
		if err != nil && !errors.Is(err, errInputTooLarge) {
			return nil, inv.usage("INPUT_UNREADABLE", fmt.Sprintf("Cannot read %s for --%s: %v", raw[1:], flagName, err), "Give an existing file after @."), false
		}
	}
	if err != nil {
		return nil, inv.usage("INPUT_TOO_LARGE", source+" is larger than 8 MiB.", "The service takes far less; send fewer markers or shorter text."), false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	err = decoder.Decode(&value)
	if err == nil {
		// Anything after the value, even a stray ] or }, which the decoder would leave unread.
		if _, next := decoder.Token(); next != io.EOF {
			err = errors.New("more follows the first JSON value")
		}
	}
	if err != nil {
		return nil, inv.usage("INVALID_JSON", fmt.Sprintf("%s is not one JSON value: %v", source, err), "Quote JSON for the shell, or pass it as @file."), false
	}
	return value, exitOK, true
}

// readFile reads a file named after @, relative to the working directory, up to maxInputBytes.
func (inv *invocation) readFile(name string) ([]byte, error) {
	file, err := os.Open(inv.path(name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readLimited(file)
}

// readLimited reads everything, and fails with errInputTooLarge rather than cut an input short.
func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxInputBytes+1))
	if err == nil && len(data) > maxInputBytes {
		err = errInputTooLarge
	}
	return data, err
}

// key chooses the API token to send, and says where it came from: --api-key, then $SNAPHOP_TOKEN.
// $SNAPHOP_TOKEN is only for the service the environment names for it (ADRs 0004 and 0012): --url
// alone cannot send it elsewhere. No key is kept, and $SNAPHOP_MAPS_API_KEY is no longer read (ADR 0013).
func (inv *invocation) key() (string, string) {
	if flagged := *inv.strings["api-key"]; flagged != "" {
		return flagged, "flag"
	}
	if token := inv.env.Getenv("SNAPHOP_TOKEN"); token != "" && inv.service == inv.tokenService() {
		return token, "token"
	}
	return "", "none"
}

// tokenService is the service $SNAPHOP_TOKEN is for: $SNAPHOP_MAPS_URL's, or else the default. None,
// when $SNAPHOP_MAPS_URL is no service address.
func (inv *invocation) tokenService() string {
	service, _ := serviceURL(or(inv.env.Getenv("SNAPHOP_MAPS_URL"), DefaultURL), "$SNAPHOP_MAPS_URL")
	return service
}

// client speaks to the service's MCP server. It sends no Origin header, as no browser is involved: the
// control plane refuses a request that carries one.
func (inv *invocation) client() *mcp.Client {
	return &mcp.Client{
		Endpoint:  inv.endpoint(),
		HTTP:      inv.env.HTTP,
		UserAgent: "snaphop-maps-cli/" + inv.env.Version + " (+https://github.com/snaphop/snaphop-maps-cli)",
		Redact:    inv.redactText,
	}
}

func (inv *invocation) deadline() (context.Context, context.CancelFunc) {
	return context.WithTimeout(inv.ctx, inv.timeout)
}

func runTool(inv *invocation) int {
	arguments, code, ok := inv.arguments()
	if !ok {
		return code
	}
	return inv.callTool(inv.cmd.Tool, arguments)
}

func runCall(inv *invocation) int {
	if len(inv.positional) == 0 {
		return inv.usage("MISSING_ARGUMENT", "call needs the tool's name.", "Run `snaphop-maps tools` for their names, such as get_map.")
	}
	arguments, code, ok := inv.arguments()
	if !ok {
		return code
	}
	return inv.callTool(strings.ReplaceAll(inv.positional[0], "-", "_"), arguments)
}

// noTokenHint is the next step when no token is given for the service.
func (inv *invocation) noTokenHint() string {
	if inv.env.Getenv("SNAPHOP_TOKEN") != "" {
		return "$SNAPHOP_TOKEN is only sent to $SNAPHOP_MAPS_URL, or to " + DefaultURL + " when that is not set: never to another address --url names. " +
			"To use it with another service, set $SNAPHOP_MAPS_URL to its address instead of giving --url; for SnapHop Maps, leave both out."
	}
	return tokenHint + " SnapHop Maps API keys, from $SNAPHOP_MAPS_API_KEY or a credentials file, no longer work, and this program no longer reads them."
}

// callTool calls one tool and reports its answer.
func (inv *invocation) callTool(tool string, arguments map[string]any) int {
	if confirm, destructive := confirmations[tool]; destructive && !inv.on("yes") {
		return inv.usage("CONFIRMATION_REQUIRED", confirm.message, confirm.hint)
	}
	key, source := inv.key()
	inv.source = source
	if key == "" {
		return inv.usage("API_KEY_REQUIRED", "No API token was given for "+inv.service+". Nothing was sent.", inv.noTokenHint())
	}
	inv.sent, inv.header = key, true
	ctx, cancel := inv.deadline()
	defer cancel()
	result, failure := inv.client().CallTool(ctx, tool, arguments, key)
	if failure != nil {
		return inv.transport(failure, tool)
	}
	if result.IsError {
		return inv.refused(result, tool)
	}
	if err := inv.writeAnswer(result.Structured); err != nil {
		return inv.unwritten(err, "The request was carried out, but its answer is lost. "+repeatHint(tool))
	}
	// The answer is read for a refused publication; what is not an object has none.
	var answer struct {
		ID               string          `json:"id"`
		PublicationError json.RawMessage `json:"publicationError"`
	}
	_ = json.Unmarshal(result.Structured, &answer)
	if len(answer.PublicationError) > 0 && string(answer.PublicationError) != "null" {
		inv.report(Problem{
			Code:    "PUBLICATION_REFUSED",
			Message: "The map is saved as a draft, but its publication was refused; publicationError says why.",
			Hint:    "Once the cause is fixed, run `snaphop-maps publish-map " + answer.ID + "`.",
			Detail:  answer.PublicationError,
		})
		return exitUnpublished
	}
	return exitOK
}

// unwritten reports an answer that could not be written to standard output.
func (inv *invocation) unwritten(err error, hint string) int {
	inv.report(Problem{Code: "OUTPUT_FAILED", Message: "Cannot write the answer to standard output: " + err.Error() + ".", Hint: hint})
	return exitUnwritten
}

func (inv *invocation) warn(code, message, hint string) {
	document, _ := json.Marshal(map[string]Problem{"warning": {Code: code, Message: message, Hint: hint}})
	inv.emit(document)
}

// secrets are the tokens this run knows: the one it sends, those given by flag or environment, and an
// old SnapHop Maps API key still in the environment, which is no longer read but still never shown.
func (inv *invocation) secrets() []string {
	candidates := []string{inv.sent, inv.env.Getenv("SNAPHOP_TOKEN"), inv.env.Getenv("SNAPHOP_MAPS_API_KEY")}
	for i, arg := range inv.env.Args {
		name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "api-key" && hasValue {
			candidates = append(candidates, value)
		} else if name == "api-key" && i+1 < len(inv.env.Args) {
			candidates = append(candidates, inv.env.Args[i+1])
		}
	}
	var keys []string
	for _, key := range candidates {
		if len(key) >= minRedacted {
			keys = append(keys, key)
		}
	}
	return keys
}

// redact takes every key out of a document for standard error: the keys this run knows, and anything
// shaped like a key. A mistyped command line can echo one back, and so can an error body from
// something between here and the service.
func (inv *invocation) redact(document []byte) []byte {
	for _, key := range inv.secrets() {
		// The key as it appears inside a JSON string.
		quoted, _ := json.Marshal(key)
		document = bytes.ReplaceAll(document, quoted[1:len(quoted)-1], []byte("[REDACTED]"))
	}
	return keyShape.ReplaceAll(document, []byte("[REDACTED]"))
}

// redactText is redact for text not yet in a document, such as an answer's body before it is cut short.
func (inv *invocation) redactText(text string) string {
	for _, key := range inv.secrets() {
		text = strings.ReplaceAll(text, key, "[REDACTED]")
		quoted, _ := json.Marshal(key)
		text = strings.ReplaceAll(text, string(quoted[1:len(quoted)-1]), "[REDACTED]")
	}
	return keyShape.ReplaceAllString(text, "[REDACTED]")
}

// transport reports a failed exchange, saying what repeating the request would do.
func (inv *invocation) transport(failure *mcp.Error, tool string) int {
	report := func(problem Problem, code int) int {
		problem.CorrelationID = failure.CorrelationID
		inv.report(problem)
		return code
	}
	// Only the control plane's own TOKEN_INVALID and TOKEN_REQUIRED are about the token. Any other 401,
	// such as a product's ASSERTION_EXPIRED, is the request's, not the token's (below).
	if failure.Status == http.StatusUnauthorized && failure.FromService && (failure.Code == "TOKEN_INVALID" || failure.Code == "TOKEN_REQUIRED") {
		problem := Problem{Code: failure.Code, Message: "The control plane asks for an API token (" + failure.Message + ").", Hint: tokenHint, Status: failure.Status}
		if failure.Code == "TOKEN_INVALID" && inv.header {
			problem.Code = "API_KEY_INVALID"
			problem.Message = "The control plane refused the API token: it is unknown, expired or revoked (" + failure.Message + ")."
			problem.Hint = refusalHints["API_KEY_INVALID"]
		}
		return report(problem, exitRefused)
	}
	// SnapHop Maps' own API and MCP server moved behind the control plane. No token is ever redirected,
	// so none is sent anywhere else: the answer says where to go.
	if failure.Code == "API_MOVED" && failure.FromService {
		detail, _ := json.Marshal(map[string]string{"mcpUrl": DefaultURL, "tokens": DashboardURL})
		return report(Problem{
			Code:    "API_MOVED",
			Message: failure.Message,
			Hint: "SnapHop Maps' MCP server is at " + DefaultURL + ", and takes an API token. Ask the user to create one for the workspace on " +
				DashboardURL + " (API tokens), set $SNAPHOP_TOKEN to it, and leave out --url and $SNAPHOP_MAPS_URL. No SnapHop Maps API key works any more.",
			Status: failure.Status,
			Detail: detail,
		}, exitRefused)
	}
	// The control plane refuses a token for another workspace, or one without SnapHop Maps' scopes, or one
	// whose workspace does not have SnapHop Maps.
	if (failure.Code == "SCOPE_DENIED" || failure.Code == "WORKSPACE_FORBIDDEN") && failure.FromService {
		return report(Problem{
			Code:    failure.Code,
			Message: failure.Message + ".",
			Hint: "Nothing was carried out. The API token cannot reach SnapHop Maps in its workspace: it may lack SnapHop Maps' scopes, or the " +
				"workspace may not have SnapHop Maps. Ask the user to check on " + DashboardURL + " that the workspace has SnapHop Maps, and to " +
				"create a token there with maps:workspace:read, or maps:workspace:write to create, change and publish maps, and set $SNAPHOP_TOKEN to it.",
			Status: failure.Status,
		}, exitRefused)
	}
	known := failure.OutcomeKnown()
	problem := Problem{Code: failure.Code, Message: failure.Message, Status: failure.Status, RetryAfter: failure.RetryAfter, OutcomeKnown: &known}
	switch {
	case !known:
		problem.Hint = repeatHint(tool)
		if failure.Code == "INVALID_RESPONSE" {
			problem.Hint += " The answer was not one this program can read: check that --url names SnapHop Maps' MCP server, such as " + DefaultURL + "."
		}
	case failure.Code == "EDGE_CHALLENGE":
		problem.Hint = "Repeating will not help. Report it to SnapHop at security@snaphop.com or through the repository's issues."
	case failure.Status == http.StatusTooManyRequests:
		problem.Hint = "Wait and try again later" + retryAfter(failure.RetryAfter) + "."
	case failure.Code == "SIGNING_UNAVAILABLE" || failure.Code == "UPSTREAM_BUSY":
		problem.Hint = "Nothing was carried out: the control plane did not pass the request on. Wait and try again shortly" + retryAfter(failure.RetryAfter) + "."
	case failure.Status == http.StatusUnauthorized && failure.FromService:
		// The control plane took the token, but the request was refused on its way to SnapHop Maps.
		if failure.Reason != "" {
			problem.Code = failure.Reason
		}
		problem.Hint = "Nothing was carried out, and the API token may be good: the request was refused after the control plane took it. " +
			"Try again. If it repeats, report it to SnapHop with correlationId. Do not ask for a new token because of this answer."
	case failure.Status == http.StatusUnauthorized && inv.header:
		problem.Hint = "Something other than the control plane refused the request before it saw the token, so the token may be good. " +
			"Check that --url names SnapHop Maps' MCP server and that no proxy in between asks for its own sign-in, then try again. " +
			"Do not ask for a new token because of this answer."
	case failure.Code == "PRODUCT_NOT_FOUND" || failure.Code == "NOT_FOUND":
		problem.Hint = "Nothing was carried out. The control plane has no SnapHop Maps at this address: leave out --url and $SNAPHOP_MAPS_URL, " +
			"or set it to " + DefaultURL + ", with $SNAPHOP_TOKEN holding the token."
	default:
		problem.Hint = "Nothing was carried out. Check that --url names SnapHop Maps' MCP server, such as " + DefaultURL + "."
	}
	return report(problem, exitTransport)
}

func retryAfter(value string) string {
	if value == "" {
		return ""
	}
	return ", after the " + value + " the service asked for"
}

// repeatHint says what to do when a tool's answer never arrived or was lost. A tool this build does
// not know may change something, so it is not called safe to repeat.
func repeatHint(tool string) string {
	if hint := repeatHints[tool]; hint != "" {
		return hint
	}
	if cmd := lookup(tool); tool == "" || (cmd != nil && cmd.ReadOnly) {
		return "It is safe to repeat."
	}
	return "It may have been carried out. Unless the tool only reads, check what it does before repeating it."
}

// repeatHints say, for each tool, what to do when its answer never arrived: the service's own
// guide, "When a connection drops".
var repeatHints = map[string]string{
	"create_map":   "The map may have been created. Run `snaphop-maps list-maps` and look for it by name before creating it again, or you may have two.",
	"update_map":   "The change may have been saved and published. Run `snaphop-maps get-map ID` and compare its draft with the change before repeating it.",
	"publish_map":  "It may have been published. Run `snaphop-maps get-map ID`: unpublishedChanges false means it was. Repeating publishes another release and counts against the publication limit.",
	"withdraw_map": "It is safe to repeat: MAP_NOT_FOUND then means the first request withdrew it.",
	"rollback_map": "It may have been made live. Run `snaphop-maps get-map ID`: if activeRelease is the release you asked for, it was.",
}

// tokenHint is the next step when SnapHop Maps behind the control plane has no token to take.
const tokenHint = "Ask the user to create an API token for the workspace on " + DashboardURL +
	" (API tokens), with maps:workspace:write to create, change and publish maps, and set $SNAPHOP_TOKEN to it. Never put it on the command line or in a file you show."

// confirmations are the tools the service calls destructive, which run only with --yes: what each
// would do, and how to confirm it. TestEveryDestructiveCommandNeedsConfirming holds it to the command table.
var confirmations = map[string]struct{ message, hint string }{
	"withdraw_map": {"Withdrawing a map takes it down for good and cannot be undone.", "Add --yes to withdraw it."},
}

// refusalHints say what to do next about a refusal, by the service's code.
var refusalHints = map[string]string{
	"API_KEY_INVALID": "Ask the user to create a new API token for the workspace on " + DashboardURL +
		" (API tokens), and set $SNAPHOP_TOKEN to it. A SnapHop Maps API key does not work here.",
	"TOO_MANY_REQUESTS":      "Wait and try again later.",
	"MAP_INVALID":            "error.fields names every refused field by its path, such as markers[3].position. Positions are [longitude, latitude].",
	"MAP_NOT_FOUND":          "Run `snaphop-maps list-maps` for the ids this token can reach.",
	"MAP_LIMIT_REACHED":      "The workspace holds as many maps as it may. Withdraw one it no longer needs with `snaphop-maps withdraw-map ID --yes`.",
	"DRAFT_CHANGED":          "Read the map again with `snaphop-maps get-map ID` and redo the change.",
	"RELEASE_UNAVAILABLE":    "Run `snaphop-maps list-releases ID` for the releases that can be made live. A map never published has none.",
	"ACTIVE_RELEASE_CHANGED": "Another release went live since you looked. Run `snaphop-maps list-releases ID` and decide again.",
	"INVALID_ARGUMENTS":      "Run `snaphop-maps tools` for the arguments each tool takes.",
	"UNKNOWN_TOOL":           "Run `snaphop-maps tools` for the tools the service has. Accounts, members, invitations and API tokens are managed on " + DashboardURL + ".",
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
	if hint := refusalHints[code]; hint != "" {
		answer.Error["hint"], _ = json.Marshal(hint)
	}
	if _, given := answer.Error["correlationId"]; !given && result.CorrelationID != "" {
		answer.Error["correlationId"], _ = json.Marshal(result.CorrelationID)
	}
	document, _ := json.Marshal(answer)
	inv.emit(document)
	return exitRefused
}

// rpcCommand is a command that sends one MCP method and prints its result. It sends the token, since
// SnapHop Maps behind the control plane answers nothing without one, and sends nothing without one.
func rpcCommand(method string) func(*invocation) int {
	return func(inv *invocation) int {
		key, source := inv.key()
		inv.source = source
		inv.sent, inv.header = key, key != ""
		var params any = map[string]any{}
		if method == "initialize" {
			params = map[string]any{
				"protocolVersion": mcp.ProtocolVersion,
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "snaphop-maps-cli", "version": inv.env.Version},
			}
		}
		ctx, cancel := inv.deadline()
		defer cancel()
		result, failure := inv.client().Call(ctx, method, params, key)
		if failure != nil {
			return inv.transport(failure, "")
		}
		return inv.answer(result)
	}
}

// runCredentials says which token a command would send and where it comes from, never the token.
func runCredentials(inv *invocation) int {
	_, source := inv.key()
	document, _ := json.Marshal(map[string]any{"url": inv.service, "endpoint": inv.endpoint(), "keySource": source})
	return inv.answer(document)
}

func (inv *invocation) on(name string) bool {
	value, ok := inv.switches[name]
	return ok && *value
}

// writeAnswer writes one JSON document to standard output, on one line or indented with --pretty.
func (inv *invocation) writeAnswer(document []byte) error {
	var out bytes.Buffer
	if inv.pretty {
		_ = json.Indent(&out, document, "", "  ")
	} else {
		_ = json.Compact(&out, document)
	}
	out.WriteByte('\n')
	_, err := inv.env.Stdout.Write(out.Bytes())
	return err
}

// answer writes a command's answer, and reports it when standard output cannot take it.
func (inv *invocation) answer(document []byte) int {
	if err := inv.writeAnswer(document); err != nil {
		return inv.unwritten(err, "Run it again with standard output going somewhere that can take it.")
	}
	return exitOK
}

// text writes text, such as help, to standard output.
func (inv *invocation) text(text string) int {
	if _, err := io.WriteString(inv.env.Stdout, text); err != nil {
		return inv.unwritten(err, "Run it again with standard output going somewhere that can take it.")
	}
	return exitOK
}

// emit writes one JSON document to standard error, always on one line, with every key taken out.
func (inv *invocation) emit(document []byte) {
	var out bytes.Buffer
	if json.Compact(&out, inv.redact(document)) != nil {
		// A key this run knows can match more than text, such as digits in a number, and leave no JSON
		// behind: then each name, string and number is redacted on its own.
		var value any
		decoder := json.NewDecoder(bytes.NewReader(document))
		decoder.UseNumber()
		_ = decoder.Decode(&value)
		redacted, _ := json.Marshal(inv.redactValue(value))
		out.Reset()
		out.Write(redacted)
	}
	out.WriteByte('\n')
	_, _ = inv.env.Stderr.Write(out.Bytes())
}

// redactValue is redact for a decoded document: a number that holds a key becomes the string
// [REDACTED], so the document stays JSON.
func (inv *invocation) redactValue(value any) any {
	switch v := value.(type) {
	case string:
		return inv.redactText(v)
	case json.Number:
		if redacted := inv.redactText(string(v)); redacted != string(v) {
			return redacted
		}
	case []any:
		for i, item := range v {
			v[i] = inv.redactValue(item)
		}
	case map[string]any:
		redacted := map[string]any{}
		for name, item := range v {
			redacted[inv.redactText(name)] = inv.redactValue(item)
		}
		return redacted
	}
	return value
}

func (inv *invocation) report(problem Problem) {
	document, _ := json.Marshal(map[string]Problem{"error": problem})
	inv.emit(document)
}

func (inv *invocation) usage(code, message, hint string) int {
	inv.report(Problem{Code: code, Message: message, Hint: hint})
	return exitUsage
}

func (inv *invocation) fail(code, message, hint string) int {
	inv.report(Problem{Code: code, Message: message, Hint: hint})
	return exitFailure
}

// usage reports a command line that names no command, before there is an invocation.
func usage(env Env, code, message, hint string) int {
	return (&invocation{env: env}).usage(code, message, hint)
}
