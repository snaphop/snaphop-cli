package cli

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/snaphop/snaphop-cli/internal/mcp"
)

const about = `snaphop reaches the tools of SnapHop's products behind the control plane, at
https://mcp.snaphop.ai/<product>, one command per tool: snaphop maps create-map,
snaphop jobrobot tools, snaphop sign call TOOL. It is built for AI agents: standard
output is one JSON document, and a failure is one JSON error on standard error with an
exit status saying what kind it was.`

const start = `Start:
  export SNAPHOP_TOKEN=...   # an API token a workspace's owner or admin creates on
                             # https://dash.snaphop.ai (API tokens)
  snaphop products
  snaphop maps create-map --name "Coffee in Lisbon" \
    --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira"}]'

A token decides the workspace, so no command names one. Or keep a token, read from
standard input, with: snaphop auth login --with-token --workspace ws_...
Nothing here confirms anything for a person: a proposal exits 8 with a link to dash,
where a person confirms it. ` + "`snaphop schema`" + ` describes all of this as JSON.`

// overview is the program's help.
func overview() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s\n\nProducts, each `snaphop PRODUCT COMMAND`:\n", about, start)
	for _, p := range products {
		fmt.Fprintf(&b, "  %-18s %s, at %s\n", p.Slug, p.Name, p.defaultEndpoint())
	}
	b.WriteString("\nCommands:\n")
	for _, cmd := range localCommands() {
		fmt.Fprintf(&b, "  %-18s %s\n", cmd.Name, cmd.Summary)
	}
	b.WriteString("\nGlobal flags, taken before or after the command:\n")
	writeFlags(&b, globalFlags)
	b.WriteString("\nEnvironment, read in this order for a credential:\n")
	for _, variable := range environment {
		fmt.Fprintf(&b, "  %s\n      %s\n", variable.Name, variable.Description)
	}
	b.WriteString("\nExit statuses:\n")
	for _, status := range exitStatuses {
		fmt.Fprintf(&b, "  %d  %s\n", status.Code, status.Meaning)
	}
	b.WriteString("\nRun `snaphop help PRODUCT` for a product's commands, and `snaphop help PRODUCT COMMAND` for one.\n")
	return b.String()
}

// productHelp is one product's help.
func productHelp(p *product) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: snaphop %s COMMAND [flags]\n\n%s, through its MCP server at %s.\n", p.Slug, p.Name, p.defaultEndpoint())
	if p.tools == nil {
		fmt.Fprintf(&b, "This build has no commands for its tools yet: `snaphop %s tools` lists them, and\n`snaphop %s call TOOL --args JSON` calls any of them.\n", p.Slug, p.Slug)
	}
	b.WriteString("\nCommands:\n")
	for _, cmd := range p.commands() {
		fmt.Fprintf(&b, "  %-18s %s\n", cmd.Name, cmd.Summary)
	}
	fmt.Fprintf(&b, "\nRun `snaphop help %s COMMAND` for one command.\n", p.Slug)
	return b.String()
}

// commandHelp is one command's help.
func commandHelp(p *product, cmd *command) string {
	var b strings.Builder
	line := "snaphop " + cmd.Name
	if p != nil {
		line = "snaphop " + p.Slug + " " + cmd.Name
	}
	if cmd.Positional != "" {
		line += " [" + strings.ToUpper(cmd.Positional) + "]"
	}
	fmt.Fprintf(&b, "Usage: %s [flags]\n\n%s\n", line, cmd.Description)
	if cmd.Tool != "" {
		fmt.Fprintf(&b, "\nMCP tool: %s\n", cmd.Tool)
	}
	if cmd.Destructive {
		b.WriteString("Its product calls it destructive, so it needs --yes.\n")
	}
	if len(cmd.Flags) > 0 {
		b.WriteString("\nFlags:\n")
		writeFlags(&b, cmd.Flags)
	}
	fmt.Fprintf(&b, "\nExample:\n  %s\n\nGlobal flags: %s. See `snaphop help`.\n", cmd.Example, globalFlagNames())
	return b.String()
}

func writeFlags(b *strings.Builder, flags []flagSpec) {
	for _, spec := range flags {
		name := "--" + spec.Name
		if spec.Kind != kindLocal && spec.Kind != kindBool {
			name += " " + string(spec.Kind)
		}
		if spec.Required {
			name += " (required)"
		}
		description := spec.Description
		if len(spec.Schema) > 0 && spec.Kind == kindJSON {
			description = strings.TrimSpace(description + " JSON Schema: " + string(spec.Schema))
		}
		fmt.Fprintf(b, "  %s\n      %s\n", name, description)
	}
}

func runHelp(inv *invocation) int {
	if len(inv.positional) == 0 {
		return inv.text(overview())
	}
	p := findProduct(inv.positional[0])
	switch {
	case p != nil && len(inv.positional) == 1:
		return inv.text(productHelp(p))
	case p != nil:
		if cmd := p.lookup(inv.positional[1]); cmd != nil {
			return inv.text(commandHelp(p, cmd))
		}
		return inv.usage("UNKNOWN_COMMAND", fmt.Sprintf("%s has no command %q.", p.Name, inv.positional[1]), "Run `snaphop help "+p.Slug+"` for its commands.")
	case len(inv.positional) == 1 && lookup(inv.positional[0]) != nil:
		return inv.text(commandHelp(nil, lookup(inv.positional[0])))
	}
	return inv.usage("UNKNOWN_COMMAND", fmt.Sprintf("There is no command or product %q.", strings.Join(inv.positional, " ")), "Run `snaphop help` for every product and command.")
}

// productSchema is one product as the schema describes it.
func productSchema(p *product) map[string]any {
	described := map[string]any{"product": p.Slug, "name": p.Name, "mcpUrl": p.defaultEndpoint(), "commands": p.commands(), "toolFile": nil}
	if p.tools != nil {
		described["toolFile"] = map[string]any{"commit": p.tools.Commit, "sha256": p.tools.SHA256, "tools": len(p.tools.Tools)}
	}
	return described
}

func runSchema(inv *invocation) int {
	var described []map[string]any
	for _, p := range products {
		described = append(described, productSchema(p))
	}
	return inv.answerJSON(map[string]any{
		"name":            "snaphop",
		"version":         inv.env.Version,
		"description":     strings.Join(strings.Fields(about), " "),
		"protocolVersion": mcp.ProtocolVersion,
		"mcpUrl":          DefaultMCPURL,
		"apiUrl":          DefaultAPIURL,
		"dashboardUrl":    DashboardURL,
		"products":        described,
		"commands":        localCommands(),
		"globalFlags":     globalFlags,
		"environment":     environment,
		"exitStatuses":    exitStatuses,
		"skillClients":    skillClients,
		"output": map[string]string{
			"stdout":  "On success, one JSON document: the tool's structured result, exactly as the product gave it.",
			"stderr":  `On failure, {"error": {"code", "message", "hint", ...}}; a warning is {"warning": {...}}. One JSON document per line.`,
			"secrets": "No output holds a token or an agent session. A kept token is in the system keychain, or a file only its owner can read.",
		},
	})
}

func runVersion(inv *invocation) int {
	built := []map[string]any{}
	for _, p := range products {
		if p.tools != nil {
			built = append(built, map[string]any{"product": p.Slug, "commit": p.tools.Commit, "sha256": p.tools.SHA256, "tools": len(p.tools.Tools)})
		}
	}
	return inv.answerJSON(map[string]any{
		"name":            "snaphop",
		"version":         inv.env.Version,
		"protocolVersion": mcp.ProtocolVersion,
		"toolFiles":       built,
	})
}

// Version is the program's version: the one set at build time, or else the module version that
// `go install` recorded, or else "dev".
func Version(stamped string, buildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != "" && stamped != "dev" {
		return stamped
	}
	if info, ok := buildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
