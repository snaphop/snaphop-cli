// Package cli is the snaphop command line: the MCP tools of SnapHop's products behind the control
// plane as commands for AI agents, `snaphop <product> <tool>` (Stack ADR 0022). Every command writes
// one JSON document to standard output on success, and one JSON error to standard error otherwise,
// with an exit status that says which kind of failure it was.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/snaphop/snaphop-cli/internal/mcp"
)

// DefaultTimeout is how long a command waits for an answer: a Maps publication takes 5 to 10
// seconds, and its guide asks for at least 30.
const DefaultTimeout = 60 * time.Second

// maxInputBytes bounds a JSON argument read from a file or standard input.
const maxInputBytes = 8 << 20

// errInputTooLarge is an input over maxInputBytes.
var errInputTooLarge = errors.New("larger than 8 MiB")

// minRedacted is the shortest secret taken out of standard error. No real token is shorter, and a
// shorter value would also match ordinary text.
const minRedacted = 8

// secretShape is what a SnapHop secret looks like: a control plane API token, sh_, an 8-character
// prefix, _ and a 43-character secret, or enough of its secret to matter, or an old SnapHop Maps
// API key, sh_agent_ and 43 more. A secret this run was never told of, such as one typed where a
// command's name goes, is still taken out of standard error.
var secretShape = regexp.MustCompile(`sh_[a-z]+_[A-Za-z0-9_-]{8,}|sh_[A-Za-z0-9_-]{8}_[A-Za-z0-9_-]{8,}`)

// Env is everything a run reads from and writes to, so that tests can supply their own.
type Env struct {
	Args   []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	// HomeDir is where skills are installed for the user; ConfigDir where kept tokens are recorded.
	HomeDir   func() (string, error)
	ConfigDir func() (string, error)
	// Dir is the working directory relative paths are read against; empty means the process's.
	Dir string
	// HTTP sends requests; nil means a client that follows no redirects and offers https hosts only
	// the hybrid post-quantum key exchange (ADR 0019).
	HTTP    *http.Client
	Version string

	// The rest is this system's, unless a test gives its own.
	goos           string
	lookPath       func(string) (string, error)
	program        programRunner
	programTimeout time.Duration
	lockWait       time.Duration
	// exposed is the credentials file's rule for a file others may read; nil is this system's.
	exposed     func(fs.FileMode) bool
	releaseKeys []string
	now         func() time.Time
}

// Problem is a failure reported to the caller as {"error": Problem}, or a warning as {"warning": Problem}.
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
	// ExitStatus is the exit status of the program $SNAPHOP_TOKEN_COMMAND names, when it failed.
	ExitStatus *int `json:"exitStatus,omitempty"`
	// Revoked says, when a token could not be kept or was forgotten, whether it was revoked.
	Revoked *bool `json:"revoked,omitempty"`
}

type invocation struct {
	env        Env
	ctx        context.Context
	product    *product
	cmd        *command
	fs         *flag.FlagSet
	positional []string
	set        map[string]bool
	strings    map[string]*string
	switches   map[string]*bool
	pretty     bool
	// endpoint is the product's MCP server this command reaches.
	endpoint  string
	timeout   time.Duration
	stdinUsed bool
	// known are the secrets this run holds: the token or session it sends, a token it read or ran a
	// program for. They are taken out of everything it writes.
	known []string
	// header says whether a token went as the Authorization header.
	header bool
}

// Run runs one snaphop command line and returns its exit status.
func Run(ctx context.Context, env Env) int {
	return run(ctx, defaults(env))
}

// defaults fills in what a caller left out with this system's own.
func defaults(env Env) Env {
	if env.HTTP == nil {
		env.HTTP = newHTTPClient(nil)
	}
	if env.goos == "" {
		env.goos = goos
	}
	if env.lookPath == nil {
		env.lookPath = lookPath
	}
	if env.program == nil {
		env.program = runProgram
	}
	if env.programTimeout == 0 {
		env.programTimeout = ProgramTimeout
	}
	if env.releaseKeys == nil {
		env.releaseKeys = releaseKeys
	}
	if env.now == nil {
		env.now = time.Now
	}
	return env
}

// run runs a command line whose Env has its defaults.
func run(ctx context.Context, env Env) int {
	name, rest, stray := splitCommand(env.Args)
	if name == "" && stray != "" {
		return usage(env, "INVALID_FLAG", stray+" is not a flag of this program.",
			"Run `snaphop help` for its commands and flags; give a command's own flags after its name.")
	}
	if name == "" {
		return (&invocation{env: env}).text(overview())
	}
	if stray != "" {
		// The value after an unknown flag was taken as the command's name, and may be a token.
		return usage(env, "INVALID_FLAG", stray+" is not a flag that can come before the command.",
			"Only "+globalFlagNames()+" come before it; give the command's own flags after its name.")
	}
	inv := &invocation{env: env, ctx: ctx}
	if p := findProduct(name); p != nil {
		inv.product = p
		name, rest, stray = splitCommand(rest)
		switch {
		case stray != "":
			return inv.usage("INVALID_FLAG", stray+" is not a flag that can come before "+p.Slug+"'s command.",
				"Give the command's own flags after its name: `snaphop "+p.Slug+" COMMAND --flag value`.")
		case name == "":
			return inv.text(productHelp(p))
		}
		inv.cmd = p.lookup(name)
		if inv.cmd == nil {
			return inv.usage("UNKNOWN_COMMAND", fmt.Sprintf("%s has no command %q.", p.Name, name),
				"Run `snaphop help "+p.Slug+"` for its commands, or `snaphop "+p.Slug+" call TOOL --args JSON` for a tool this build has none for.")
		}
	} else if inv.cmd = lookup(name); inv.cmd == nil {
		return inv.usage("UNKNOWN_COMMAND", fmt.Sprintf("There is no command or product %q.", name),
			"Run `snaphop schema` for every command as JSON, `snaphop products` for the products, or `snaphop help`.")
	}
	if code, ok := inv.parse(rest); !ok {
		return code
	}
	if inv.cmd.run != nil {
		return inv.cmd.run(inv)
	}
	return runTool(inv)
}

// splitCommand finds the first word that is not a global flag or its value, and returns the rest of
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

// parse reads the command's flags, which may come before or after its positional arguments.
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
				return inv.text(commandHelp(inv.product, inv.cmd)), false
			}
			return inv.usage("INVALID_FLAG", err.Error(), "Run `"+inv.helpCommand()+"` for its flags."), false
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
	if len(inv.positional) > inv.cmd.positionals() {
		return inv.usage("UNEXPECTED_ARGUMENT", fmt.Sprintf("%s takes no argument %q.", inv.cmd.Name, inv.positional[len(inv.positional)-1]),
			"Run `"+inv.helpCommand()+"`."), false
	}
	if inv.cmd.offline {
		return exitOK, true
	}
	inv.timeout = DefaultTimeout
	if raw := *inv.strings["timeout"]; raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			return inv.usage("INVALID_FLAG", fmt.Sprintf("--timeout %q is not a positive duration.", raw), "Give it as 60s or 2m."), false
		}
		inv.timeout = timeout
	}
	if inv.product == nil {
		return exitOK, true
	}
	endpoint, problem := inv.productEndpoint()
	if problem != nil {
		inv.report(*problem)
		return exitUsage, false
	}
	inv.endpoint = endpoint
	return exitOK, true
}

func (inv *invocation) flags() []flagSpec {
	return append(append([]flagSpec{}, globalFlags...), inv.cmd.Flags...)
}

// helpCommand is the command line that explains this command.
func (inv *invocation) helpCommand() string {
	if inv.product != nil {
		return "snaphop help " + inv.product.Slug + " " + inv.cmd.Name
	}
	return "snaphop help " + inv.cmd.Name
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
		if given, ok := object["apiKey"]; ok && inv.product.overlay.refuseAPIKey {
			// Whatever it holds is taken out of standard error.
			if text, _ := given.(string); text != "" {
				inv.known = append(inv.known, text)
			}
			code := inv.usage("API_KEY_ARGUMENT", "--args gives apiKey, which no tool of "+inv.product.Name+" behind the control plane takes: "+
				"a token goes only as an Authorization header. Nothing was sent.",
				"Leave apiKey out of --args, and set $SNAPHOP_TOKEN to a token instead.")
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
		case kindNumber:
			raw := *inv.strings[spec.Name]
			if _, err := strconv.ParseFloat(raw, 64); err != nil || !json.Valid([]byte(raw)) {
				return nil, inv.usage("INVALID_FLAG", fmt.Sprintf("--%s %q is not a number.", spec.Name, raw), "Give it as a JSON number, such as 2.5."), false
			}
			arguments[spec.Argument] = json.Number(raw)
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
			return nil, inv.usage("MISSING_ARGUMENT", fmt.Sprintf("%s needs --%s.", inv.cmd.Name, spec.Name), "Run `"+inv.helpCommand()+"`."), false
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
		data, err = readLimited(inv.env.Stdin, maxInputBytes)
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
		return nil, inv.usage("INPUT_TOO_LARGE", source+" is larger than 8 MiB.", "The service takes far less; send less at once."), false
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
	return readLimited(file, maxInputBytes)
}

// readLimited reads everything, and fails with errInputTooLarge rather than cut an input short.
func readLimited(r io.Reader, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err == nil && len(data) > limit {
		err = errInputTooLarge
	}
	return data, err
}

func (inv *invocation) deadline() (context.Context, context.CancelFunc) {
	return context.WithTimeout(inv.ctx, inv.timeout)
}

func (inv *invocation) on(name string) bool {
	value, ok := inv.switches[name]
	return ok && *value
}

// unwritten reports an answer that could not be written to standard output.
func (inv *invocation) unwritten(err error, hint string) int {
	inv.report(Problem{Code: "OUTPUT_FAILED", Message: "Cannot write the answer to standard output: " + err.Error() + ".", Hint: hint})
	return exitUnwritten
}

func (inv *invocation) warn(problem Problem) {
	document, _ := json.Marshal(map[string]Problem{"warning": problem})
	inv.emit(document)
}

// secrets are the secrets this run knows: those it holds, those in the environment, and any given to
// the snaphop-maps alias's --api-key, which it refuses, or still in $SNAPHOP_MAPS_API_KEY, which no
// longer works but is still never shown.
func (inv *invocation) secrets() []string {
	candidates := append([]string{inv.env.Getenv("SNAPHOP_TOKEN"), inv.env.Getenv("SNAPHOP_AGENT_SESSION"), inv.env.Getenv("SNAPHOP_MAPS_API_KEY")}, inv.known...)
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

// redact takes every secret out of a document for standard error: the secrets this run knows, and
// anything shaped like a token. A mistyped command line can echo one back, and so can an error body
// from something between here and the service.
func (inv *invocation) redact(document []byte) []byte {
	for _, key := range inv.secrets() {
		// The secret as it appears inside a JSON string.
		quoted, _ := json.Marshal(key)
		document = bytes.ReplaceAll(document, quoted[1:len(quoted)-1], []byte("[REDACTED]"))
	}
	return secretShape.ReplaceAll(document, []byte("[REDACTED]"))
}

// redactText is redact for text not yet in a document, such as an answer's body before it is cut short.
func (inv *invocation) redactText(text string) string {
	for _, key := range inv.secrets() {
		text = strings.ReplaceAll(text, key, "[REDACTED]")
		quoted, _ := json.Marshal(key)
		text = strings.ReplaceAll(text, string(quoted[1:len(quoted)-1]), "[REDACTED]")
	}
	return secretShape.ReplaceAllString(text, "[REDACTED]")
}

// writeAnswer writes one JSON document to standard output, on one line or indented with --pretty. A
// secret this run holds is taken out even there: an answer that echoes the token sent never shows it.
// Each such secret was checked to have a token's or a session's shape, which JSON can hold only
// inside a string.
func (inv *invocation) writeAnswer(document []byte) error {
	for _, key := range inv.known {
		document = bytes.ReplaceAll(document, []byte(key), []byte("[REDACTED]"))
	}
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

// answerJSON is answer for a value this program built, which always encodes.
func (inv *invocation) answerJSON(value any) int {
	document, _ := json.Marshal(value)
	return inv.answer(document)
}

// text writes text, such as help, to standard output.
func (inv *invocation) text(text string) int {
	if _, err := io.WriteString(inv.env.Stdout, text); err != nil {
		return inv.unwritten(err, "Run it again with standard output going somewhere that can take it.")
	}
	return exitOK
}

// emit writes one JSON document to standard error, always on one line, with every secret taken out.
func (inv *invocation) emit(document []byte) {
	var out bytes.Buffer
	if json.Compact(&out, inv.redact(document)) != nil {
		// A secret this run knows can match more than text, such as digits in a number, and leave no
		// JSON behind: then each name, string and number is redacted on its own.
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

// redactValue is redact for a decoded document: a number that holds a secret becomes the string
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

// client speaks to the product's MCP server. It sends no Origin header, as no browser is involved: the
// control plane refuses a request that carries one.
func (inv *invocation) client() *mcp.Client {
	return &mcp.Client{
		Endpoint:  inv.endpoint,
		HTTP:      inv.env.HTTP,
		UserAgent: userAgent(inv.env.Version),
		Redact:    inv.redactText,
	}
}

// userAgent names this program to the services it calls.
func userAgent(version string) string {
	return "snaphop-cli/" + version + " (+https://github.com/snaphop/snaphop-cli)"
}
