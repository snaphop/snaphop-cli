package cli

// The command table. Local commands are listed here; each product's commands are built from its
// copied tool file and its overlay (products.go). Help, the schema command and argument parsing are all
// read from these tables, so they cannot drift apart.

import (
	"encoding/json"
	"strings"
)

type kind string

const (
	kindString kind = "string"  // sent as a JSON string
	kindJSON   kind = "json"    // parsed as JSON, inline, @file or - for standard input
	kindBool   kind = "boolean" // sent only when given, so the service's default applies
	kindLocal  kind = "switch"  // read by this program, never sent

	kindInteger  kind = "integer"  // sent as a JSON number, a whole one
	kindNumber   kind = "number"   // sent as a JSON number
	kindDuration kind = "duration" // a Go duration, such as 90s
)

type flagSpec struct {
	Name        string `json:"name"`
	Argument    string `json:"argument,omitempty"`
	Kind        kind   `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description"`
	// Schema is the argument's JSON Schema, as the product's tool file states it.
	Schema json.RawMessage `json:"schema,omitempty"`
}

type command struct {
	Name        string     `json:"name"`
	Tool        string     `json:"tool,omitempty"`
	Summary     string     `json:"summary"`
	Description string     `json:"description"`
	Positional  string     `json:"positional,omitempty"`
	Flags       []flagSpec `json:"flags"`
	ReadOnly    bool       `json:"readOnly"`
	Destructive bool       `json:"destructive"`
	Example     string     `json:"example"`
	// run is a command that is no tool call.
	run func(*invocation) int
	// offline is a command that reaches nothing, and so reads neither the environment's addresses nor
	// --timeout.
	offline bool
	// most is how many positional arguments it takes, when more than one.
	most int
}

// positionals is how many positional arguments the command takes.
func (c *command) positionals() int {
	switch {
	case c.most > 0:
		return c.most
	case c.Positional != "":
		return 1
	}
	return 0
}

var (
	argsFlag = flagSpec{
		Name: "args", Kind: kindJSON,
		Description: "The tool's whole argument object as JSON, inline, @file or - for standard input. Flags override its fields.",
	}
	yesFlag = flagSpec{
		Name: "yes", Kind: kindLocal,
		Description: "Confirm a tool its product calls destructive (destructiveHint: true). It guards against a slip only: it confirms nothing for a person, and the product still decides.",
	}
)

// localCommands are the commands that are no product's.
func localCommands() []*command {
	table := []*command{
		{
			Name: "products", ReadOnly: true,
			Summary: "The products this build knows",
			Description: "Lists the products this build reaches: each one's slug, name and MCP server, and how many tools its " +
				"copied tool file holds, for which this build has commands. A product without one has tools, call, guide " +
				"and ping. Reads nothing remote.",
			Example: "snaphop products",
			run:     runProducts,
			offline: true,
		},
		{
			Name: "auth", Positional: "action",
			Summary: "Keep a token, see which would be sent, or forget it",
			Description: "`auth login --with-token --workspace ws_...` reads a SnapHop API token from standard input and keeps " +
				"it for that workspace, in the system keychain where one can be reached and otherwise in a file only you " +
				"can read, bound to the control plane it is for. Browser sign-in comes with the control plane's flow for " +
				"it. `auth status` says which token a command would send and where it comes from, never the token. " +
				"`auth logout` revokes the kept token and forgets it.",
			Flags: []flagSpec{
				{Name: "with-token", Kind: kindLocal, Description: "For login: read the token from standard input, one line."},
			},
			Example: "snaphop auth status",
			run:     runAuth,
		},
		{
			Name: "workspace", Positional: "action", most: 2,
			Summary: "List the workspaces with kept tokens, or choose one",
			Description: "`workspace list` lists the workspaces this program keeps a token for, and which is active. " +
				"`workspace use ws_...` makes one active: its token is the one commands send. A token from the " +
				"environment always wins over a kept one.",
			Example: "snaphop workspace list",
			run:     runWorkspace,
			offline: true,
		},
		{
			Name: "verify-release", Positional: "directory",
			Summary: "Check a downloaded release's signature and files",
			Description: "Checks a release downloaded into DIRECTORY: the ML-DSA-65 signature over release-manifest.txt, " +
				"with a key this build trusts, then that the manifest names the release asked for and the SHA256SUMS " +
				"beside it, then every file SHA256SUMS lists that is there. It refuses a release older than this " +
				"program unless given --allow-older.",
			Flags: []flagSpec{
				{Name: "tag", Kind: kindString, Description: "The release to expect, such as v0.10.0. Without it, any release as new as this program."},
				{Name: "allow-older", Kind: kindLocal, Description: "Accept a release older than this program."},
			},
			Example: "snaphop verify-release ~/Downloads/snaphop-v0.10.0 --tag v0.10.0",
			run:     runVerifyRelease,
			offline: true,
		},
		{
			Name: "skill", Positional: "action",
			Summary: "The Agent Skill for this CLI: print, install or pack it",
			Description: "Without an action, prints the Agent Skill (SKILL.md) that teaches an AI agent to use this CLI. " +
				"`skill install --client NAME` copies it where that client looks for skills: claude (Claude Code), codex " +
				"(OpenAI Codex), gemini (Gemini CLI), grok (Grok Build), cursor (Cursor), or agents (the shared " +
				".agents/skills directory). It goes under the home directory, or under --project for one project, and " +
				"replaces any copy already there. `skill pack` writes the skill as a zip to upload to claude.ai, ChatGPT " +
				"or a model API.",
			Flags: []flagSpec{
				{Name: "client", Kind: kindString,
					Description: "For install: claude, codex, gemini, grok, cursor or agents."},
				{Name: "project", Kind: kindString,
					Description: "For install: a project directory to install into instead of the home directory."},
				{Name: "output", Kind: kindString,
					Description: "For pack: the zip file to write. Defaults to " + defaultSkillZip + "."},
			},
			Example: "snaphop skill install --client claude",
			run:     runSkill,
			offline: true,
		},
		{
			Name: "schema", ReadOnly: true,
			Summary:     "Describe this program as JSON",
			Description: "Answers this program's products, commands, flags, environment, output and exit statuses as one JSON document, for an agent to read instead of the help.",
			Example:     "snaphop schema",
			run:         runSchema,
			offline:     true,
		},
		{
			Name: "version", ReadOnly: true,
			Summary:     "This program's version, and what it was built from",
			Description: "Answers this program's version, the MCP protocol version it speaks, and for each product with a copied tool file the product's commit and the file's SHA-256.",
			Example:     "snaphop version",
			run:         runVersion,
			offline:     true,
		},
		{
			Name: "help", ReadOnly: true, Positional: "topic", most: 2,
			Summary:     "Help for the program, a product or one command",
			Description: "Explains the program, or with a product's slug that product, or with a product and a command, or a command of its own, that command, in text.",
			Example:     "snaphop help maps create-map",
			run:         runHelp,
			offline:     true,
		},
	}
	for _, cmd := range table {
		if cmd.Flags == nil {
			cmd.Flags = []flagSpec{} // an empty list in the schema, not null
		}
	}
	return table
}

// lookup finds a local command by its name.
func lookup(name string) *command {
	for _, cmd := range localCommands() {
		if cmd.Name == name {
			return cmd
		}
	}
	return nil
}

// globalFlags are taken by every command, before or after its name.
var globalFlags = []flagSpec{
	{Name: "url", Kind: kindString,
		Description: "The product's MCP server, for this command alone. A token from the environment or a kept one is never sent to it unless it is the address that token is for; give $SNAPHOP_MCP_URL to reach another control plane. Plain http is refused except to this machine."},
	{Name: "workspace", Kind: kindString,
		Description: "The workspace whose kept token to send, as ws_..., for this command alone. A token from the environment wins over it."},
	{Name: "timeout", Kind: kindDuration,
		Description: "How long to wait for an answer, as a Go duration. Defaults to 60s."},
	{Name: "pretty", Kind: kindLocal,
		Description: "Indent the JSON written to standard output. Standard error keeps one JSON document per line."},
}

// globalFlagNames are the global flags, as help names them.
func globalFlagNames() string {
	var names []string
	for _, spec := range globalFlags {
		names = append(names, "--"+spec.Name)
	}
	return strings.Join(names, ", ")
}

type environmentVariable struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

var environment = []environmentVariable{
	{"SNAPHOP_AGENT_SESSION", "On a contained VM (control plane ADR 0066), the agent's ses_ session. Commands then send it as the SnapHop-Agent-Session header and no token, to $SNAPHOP_MCP_URL, the host's proxy, which adds the token. Refused without $SNAPHOP_MCP_URL."},
	{"SNAPHOP_TOKEN_COMMAND", "A program that prints one token, as a JSON array of its path and arguments, such as [\"snaphop-agent-key\", \"token\", \"--grant\", \"agr_...\"]. Run directly, with no shell, once per command, for at most 10 seconds; its output is read up to 4 KiB and its standard error is discarded."},
	{"SNAPHOP_TOKEN", "A SnapHop API token from " + DashboardURL + ", sh_ and the rest, for one workspace. Sent as an Authorization bearer header, only to the addresses the environment names."},
	{"SNAPHOP_MCP_URL", "Another control plane's MCP host, such as a local one, in place of " + DefaultMCPURL + "; a product's server is its address and /<product>. A kept token for " + DefaultMCPURL + " is never sent to it."},
	{"SNAPHOP_API_URL", "That control plane's API, in place of " + DefaultAPIURL + ", for auth logout. With $SNAPHOP_MCP_URL set and this not, nothing goes to " + DefaultAPIURL + "."},
	{"SNAPHOP_MAPS_URL", "SnapHop Maps' MCP server alone, as snaphop-maps 0.9.0 read it, until the snaphop-maps alias goes (2027-06-30): an address with a path is the server, and a bare one a Maps plane, whose server is at /mcp. It wins over $SNAPHOP_MCP_URL for maps."},
}

type exitStatus struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

const (
	exitOK          = 0
	exitFailure     = 1
	exitUsage       = 2
	exitRefused     = 3
	exitTransport   = 4
	exitUnpublished = 5
	exitNotKept     = 6
	exitUnwritten   = 7
	exitProposed    = 8
)

var exitStatuses = []exitStatus{
	{exitOK, "Done. Standard output holds the answer."},
	{exitFailure, "This program could not do its own part, such as reading standard input, running $SNAPHOP_TOKEN_COMMAND, reading a kept token or verifying a release. Nothing was sent to a product; auth logout may still have revoked the token before it failed to forget it, as error.message says."},
	{exitUsage, "The command line or the environment is wrong or incomplete. Nothing was sent. error.code says what to change."},
	{exitRefused, "The service refused the request and changed nothing. error.code is the service's code, or REFUSED when it gave none, and error.hint the next step. PERSON_REQUIRED means only a person can do it, on dash."},
	{exitTransport, "The exchange failed. Unless error.outcomeKnown is true, the request may have been carried out; error.hint says what to check before repeating it."},
	{exitUnpublished, "SnapHop Maps only: the map was saved but its publication was refused. Standard output holds the map, with publicationError."},
	{exitNotKept, "auth login received a token but could not keep it. It was revoked if error.revoked is true; sign in again."},
	{exitUnwritten, "The answer could not be written to standard output, although the command did its part. error.hint says what became of it, such as whether the request was carried out."},
	{exitProposed, "Proposed: nothing is applied until a person confirms it on dash. Standard output holds the product's answer, with its link, for the agent to give the person. Do not repeat the request."},
}
