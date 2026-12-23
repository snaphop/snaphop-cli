package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/snaphop/snaphop-cli/internal/catalog"
)

// DefaultMCPURL is the control plane's MCP host: a product's MCP server is DefaultMCPURL/<product>.
const DefaultMCPURL = "https://mcp.snaphop.ai"

// DefaultAPIURL is the control plane's API, where a token revokes itself.
const DefaultAPIURL = "https://api.snaphop.ai"

// DashboardURL is where people sign in to SnapHop, make API tokens, confirm what agents propose and
// manage a workspace.
const DashboardURL = "https://dash.snaphop.ai"

// LegacyMapsURL is SnapHop Maps' own address, which has answered only 410 API_MOVED to its MCP server
// since 2026-12-01. No command goes there.
const LegacyMapsURL = "https://maps.snaphop.ai"

// product is one product behind the control plane that this build reaches.
type product struct {
	Slug string
	Name string
	// tools is the product's copied tool file, when it has one: the commands generated for it.
	tools   *catalog.Product
	overlay overlay
}

// overlay is what a product's tool file cannot say: a tool's positional argument and example, what
// to do when its answer is lost, and the product's own refusal hints and exit status (Stack ADR 0022,
// decision 4). TestEveryOverlayNamesWhatTheToolFileHas holds it to the copy.
type overlay struct {
	tools map[string]toolOverlay
	// refusals are hints for the product's refusal codes.
	refusals map[string]string
	// done is the product's own exit status for a tool's answer, such as Maps' 5; nil is exitOK.
	done func(inv *invocation, structured json.RawMessage) int
	// refuseAPIKey refuses an apiKey in --args, which a product took before the control plane.
	refuseAPIKey bool
	// scopes are the product's scopes, for the hint that asks for a token; empty names none.
	scopes string
}

type toolOverlay struct {
	// positional is the argument that may be given as the first positional argument.
	positional string
	example    string
	// lost is what to do when the tool's answer never arrived.
	lost string
}

// products are the products this build knows, in the order `snaphop products` lists them.
var products = func() []*product {
	maps, _ := catalog.Lookup("maps")
	return []*product{
		{Slug: "maps", Name: "SnapHop Maps", tools: &maps, overlay: mapsOverlay},
		{Slug: "jobrobot", Name: "SnapHop Job Robot"},
		{Slug: "sign", Name: "SnapHop Sign"},
	}
}()

func findProduct(slug string) *product {
	for _, p := range products {
		if p.Slug == slug {
			return p
		}
	}
	return nil
}

// defaultEndpoint is the product's MCP server behind the control plane.
func (p *product) defaultEndpoint() string { return DefaultMCPURL + "/" + p.Slug }

// commands are the product's commands: one per tool in its copied tool file, then tools, call, guide
// and ping.
func (p *product) commands() []*command {
	var table []*command
	if p.tools != nil {
		for _, tool := range p.tools.Tools {
			table = append(table, p.toolCommand(tool))
		}
	}
	return append(table,
		&command{
			Name: "call", Positional: "tool",
			Summary: "Call any tool by name with JSON arguments",
			Description: "Calls one tool of " + p.Name + " by its MCP name with --args as its arguments, and answers as a named " +
				"command does. For a tool this build has no command for; `snaphop " + p.Slug + " tools` lists them all. " +
				"A tool this build knows as destructive needs --yes here too.",
			Flags:   []flagSpec{argsFlag, yesFlag},
			Example: "snaphop " + p.Slug + " call TOOL --args '{}'",
			run:     runCall,
		},
		&command{
			Name: "tools", ReadOnly: true,
			Summary:     "List the product's tools and their JSON Schemas",
			Description: "Answers the MCP tools/list of " + p.Name + ": every tool, its description and the JSON Schema of its arguments, as the product states them now for this token.",
			Flags:       []flagSpec{},
			Example:     "snaphop " + p.Slug + " tools",
			run:         rpcCommand("tools/list"),
		},
		&command{
			Name: "guide", ReadOnly: true,
			Summary:     "The product's own instructions for agents",
			Description: "Answers the MCP initialize of " + p.Name + ": its protocol version, name and the instructions it gives every agent.",
			Flags:       []flagSpec{},
			Example:     "snaphop " + p.Slug + " guide",
			run:         rpcCommand("initialize"),
		},
		&command{
			Name: "ping", ReadOnly: true,
			Summary:     "Check that the product answers",
			Description: "Sends the MCP server of " + p.Name + " a ping. Answers {} when it is reachable.",
			Flags:       []flagSpec{},
			Example:     "snaphop " + p.Slug + " ping",
			run:         rpcCommand("ping"),
		},
	)
}

// toolCommand is the command generated for one tool.
func (p *product) toolCommand(tool catalog.Tool) *command {
	extra := p.overlay.tools[tool.Name]
	cmd := &command{
		Name: tool.Command, Tool: tool.Name, Summary: or(tool.Title, tool.Command), Description: tool.Description,
		Positional: extra.positional, ReadOnly: tool.ReadOnly, Destructive: tool.Destructive, Flags: []flagSpec{},
	}
	example := "snaphop " + p.Slug + " " + tool.Command
	for _, argument := range tool.Arguments {
		spec := flagSpec{Name: argument.Flag, Argument: argument.Name, Kind: kind(argument.Type), Required: argument.Required,
			Description: argument.Description, Schema: json.RawMessage(argument.Schema)}
		if argument.Name == extra.positional {
			spec.Description = strings.TrimSpace(spec.Description + " May be given as the first positional argument instead.")
		}
		if argument.Required {
			example += " --" + argument.Flag + " " + strings.ToUpper(strings.ReplaceAll(argument.Flag, "-", "_"))
		}
		cmd.Flags = append(cmd.Flags, spec)
	}
	if tool.Destructive {
		cmd.Flags = append(cmd.Flags, yesFlag)
		example += " --yes"
	}
	cmd.Flags = append(cmd.Flags, argsFlag)
	cmd.Example = or(extra.example, example)
	return cmd
}

// lookup finds a command of the product by its name, or by the name of the tool it calls.
func (p *product) lookup(name string) *command {
	for _, cmd := range p.commands() {
		if cmd.Name == name || (cmd.Tool != "" && cmd.Tool == name) {
			return cmd
		}
	}
	return nil
}

// tool is the tool of this name in the product's copied tool file, if it has one.
func (p *product) tool(name string) (catalog.Tool, bool) {
	if p.tools != nil {
		for _, tool := range p.tools.Tools {
			if tool.Name == name {
				return tool, true
			}
		}
	}
	return catalog.Tool{}, false
}

// plane is the control plane the environment names: its MCP host and its API, or none for the API.
type plane struct {
	mcp, api string
	// mcpSet says $SNAPHOP_MCP_URL named it.
	mcpSet bool
}

// plane reads the control plane from the environment, or else the default one. With $SNAPHOP_MCP_URL
// set and $SNAPHOP_API_URL not, it has no API: nothing goes to the default one for another plane.
func (inv *invocation) plane() (plane, *Problem) {
	mcpRaw, apiRaw := inv.env.Getenv("SNAPHOP_MCP_URL"), inv.env.Getenv("SNAPHOP_API_URL")
	mcp, err := serviceURL(or(mcpRaw, DefaultMCPURL), "$SNAPHOP_MCP_URL")
	if err != nil {
		return plane{}, &Problem{Code: "INVALID_URL", Message: err.Error(), Hint: "Give $SNAPHOP_MCP_URL as https://host, or leave it out for " + DefaultMCPURL + "."}
	}
	p := plane{mcp: mcp, mcpSet: mcpRaw != ""}
	switch {
	case apiRaw != "":
		if p.api, err = serviceURL(apiRaw, "$SNAPHOP_API_URL"); err != nil {
			return plane{}, &Problem{Code: "INVALID_URL", Message: err.Error(), Hint: "Give $SNAPHOP_API_URL as https://host, or leave it out for " + DefaultAPIURL + "."}
		}
	case mcpRaw == "":
		p.api = DefaultAPIURL
	}
	return p, nil
}

// envEndpoint is the product's MCP server the environment names: $SNAPHOP_MAPS_URL's for maps, or
// else the plane's. A token from the environment goes only there.
func (inv *invocation) envEndpoint(pl plane) (string, *Problem) {
	if raw := inv.env.Getenv("SNAPHOP_MAPS_URL"); raw != "" && inv.product.Slug == "maps" {
		return inv.address(raw, "$SNAPHOP_MAPS_URL")
	}
	return pl.mcp + "/" + inv.product.Slug, nil
}

// productEndpoint is the product's MCP server this command reaches: --url's, or the environment's.
func (inv *invocation) productEndpoint() (string, *Problem) {
	if raw := *inv.strings["url"]; raw != "" {
		return inv.address(raw, "--url")
	}
	pl, problem := inv.plane()
	if problem != nil {
		return "", problem
	}
	endpoint, problem := inv.envEndpoint(pl)
	if problem == nil && legacyHost(endpoint) {
		problem = inv.legacy("$SNAPHOP_MCP_URL")
	}
	return endpoint, problem
}

// address is a product's MCP server given as an address. One with a path is the server itself; a bare
// one is a control plane's MCP host, and the product's slug is its path. For maps, a bare one is a
// SnapHop Maps plane, whose server is at /mcp, as snaphop-maps 0.9.0 took it.
func (inv *invocation) address(raw, source string) (string, *Problem) {
	service, err := serviceURL(raw, source)
	if err != nil {
		return "", &Problem{Code: "INVALID_URL", Message: err.Error(), Hint: "Give " + source + " as https://host/path, such as " + inv.product.defaultEndpoint() + ", or leave it out."}
	}
	if legacyHost(service) {
		return "", inv.legacy(source)
	}
	// service is scheme://host[:port][/path], whose host holds no slash, so the path is what follows
	// the first slash after the scheme; it is not parsed again.
	if strings.Contains(strings.TrimPrefix(strings.TrimPrefix(service, "https://"), "http://"), "/") {
		return service, nil
	}
	if inv.product.Slug == "maps" {
		return service + "/mcp", nil
	}
	return service + "/" + inv.product.Slug, nil
}

func (inv *invocation) legacy(source string) *Problem {
	return &Problem{Code: "INVALID_URL",
		Message: source + " names " + LegacyMapsURL + ", whose MCP server has answered only 410 API_MOVED since 2026-12-01. " +
			"SnapHop Maps' MCP server is " + DefaultMCPURL + "/maps, behind the control plane.",
		Hint: "Leave out " + source + ": commands go to " + DefaultMCPURL + "/maps by default, with a token from " + DashboardURL + "."}
}

// serviceURL checks a service address and gives it one spelling: scheme and host in lower case,
// without the scheme's own port or a trailing slash, so that a token bound to it is sent to no
// other service. source names where the address was given.
func serviceURL(raw, source string) (string, error) {
	// An address with credentials or a query may hold a secret, so an error names only where it came from.
	named := fmt.Sprintf("%s %q", source, raw)
	if strings.ContainsAny(raw, "@?#") {
		named = source
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s is not a URL", named)
	}
	scheme := strings.ToLower(u.Scheme)
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (scheme != "https" && scheme != "http") {
		return "", fmt.Errorf("%s is not an http(s) address of a service, without credentials, query or fragment", named)
	}
	// No SnapHop address needs a host outside ASCII, and one that Go's resolver would fold into another,
	// such as a fullwidth dot or letter, would get past every check of the host by name. Nor does one
	// need a percent sign, as an IPv6 zone such as [fe80::1%25en0] has, whose address could not be
	// spelled again as one URL.
	for _, b := range []byte(u.Hostname()) {
		if b >= 0x80 || b == '%' {
			return "", fmt.Errorf("%s names a host with characters outside ASCII or a percent sign, such as an IPv6 zone; give its ASCII (punycode) form, without a zone", named)
		}
	}
	if scheme == "http" && !loopback(u.Hostname()) {
		return "", fmt.Errorf("%s is plain http to another machine, which would send a token unencrypted", named)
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

// legacyHost says whether an address is on SnapHop Maps' own host, whatever its case, port, path or
// trailing dot: that host serves SnapHop Maps' MCP server no longer, and takes no control plane token.
func legacyHost(service string) bool { return onHost(service, LegacyMapsURL) }

// onHost says whether an address is on the host of another, whatever its case, port, path or
// trailing dot.
func onHost(service, other string) bool {
	u, err := url.Parse(service)
	o, _ := url.Parse(other)
	return err == nil && strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") == o.Hostname()
}

// snapHopHost says whether an address, which serviceURL has checked, is on snaphop.ai or any host under it, whatever its case, port,
// path or trailing dot: SnapHop's own services, none of which is a VM host's proxy.
// An address that cannot be parsed counts as SnapHop's, so that nothing is sent to it as a proxy.
func snapHopHost(service string) bool {
	u, err := url.Parse(service)
	host := ""
	if err == nil {
		host = strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	}
	return err != nil || host == "snaphop.ai" || strings.HasSuffix(host, ".snaphop.ai")
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// runProducts lists the products this build knows. It reads nothing remote.
func runProducts(inv *invocation) int {
	type listed struct {
		Product string  `json:"product"`
		Name    string  `json:"name"`
		MCPURL  string  `json:"mcpUrl"`
		Tools   *int    `json:"tools"`
		Commit  *string `json:"commit"`
		SHA256  *string `json:"sha256"`
	}
	list := []listed{}
	for _, p := range products {
		entry := listed{Product: p.Slug, Name: p.Name, MCPURL: p.defaultEndpoint()}
		if p.tools != nil {
			count := len(p.tools.Tools)
			entry.Tools, entry.Commit, entry.SHA256 = &count, &p.tools.Commit, &p.tools.SHA256
		}
		list = append(list, entry)
	}
	return inv.answerJSON(map[string]any{"products": list})
}
