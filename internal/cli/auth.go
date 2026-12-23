package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/snaphop/snaphop-cli/internal/credentials"
	"github.com/snaphop/snaphop-cli/internal/mcp"
)

var (
	// tokenShape is a SnapHop API token: sh_, a 6-byte prefix and a 32-byte secret, each in unpadded
	// base64url (the control plane's ScopedTokenCodec).
	tokenShape = regexp.MustCompile(`^sh_[A-Za-z0-9_-]{8}_[A-Za-z0-9_-]{43}$`)
	// sessionShape is an agent session on a contained VM (control plane ADR 0066).
	sessionShape = regexp.MustCompile(`^ses_[A-Za-z0-9_-]{8,128}$`)
	// workspaceShape is a workspace's id, as the control plane's assertions carry it.
	workspaceShape = regexp.MustCompile(`^ws_[0-9A-Za-z]{1,64}$`)
)

// maxTokenCommandOutput bounds what $SNAPHOP_TOKEN_COMMAND's program may print.
const maxTokenCommandOutput = 4 << 10

// Where a command's credential comes from, as auth status names it.
const (
	sourceSession = "agentSession"
	sourceCommand = "tokenCommand"
	sourceToken   = "token"
	sourceKept    = "kept"
	sourceNone    = "none"
)

// soft says whether a problem only means that no credential is for this address, which a command that
// reads nothing of the workspace's, such as ping, may go without.
func soft(problem *Problem) bool {
	return problem.Code == "NO_TOKEN" || problem.Code == "TOKEN_NOT_FOR_ADDRESS"
}

// credential chooses what the request carries, in the order Stack ADR 0022 sets: $SNAPHOP_AGENT_SESSION,
// then $SNAPHOP_TOKEN_COMMAND, then $SNAPHOP_TOKEN, then the kept token for the workspace. Each is sent
// only to the address it is bound to: a session to the host's proxy, a token from the environment to
// the address the environment names, a kept token to the control plane it was minted for. --url alone
// sends none of them anywhere.
func (inv *invocation) credential() (mcp.Credential, *Problem, int) {
	pl, problem := inv.plane()
	if problem != nil {
		return mcp.Credential{}, problem, exitUsage
	}
	if source := inv.source(); source != sourceNone && inv.set["workspace"] {
		inv.warn(Problem{Code: "WORKSPACE_IGNORED", Message: "--workspace chooses a kept token, but a credential from the environment (" + source + ") wins over it.",
			Hint: "The workspace is the one that credential is for. Unset it to send a kept token."})
	}
	notFor := func(source, bound string) *Problem {
		return &Problem{Code: "TOKEN_NOT_FOR_ADDRESS",
			Message: "The " + source + " is only sent to " + bound + ", not to " + inv.endpoint + ". Nothing was sent.",
			Hint: "To reach another control plane, set $SNAPHOP_MCP_URL (and $SNAPHOP_API_URL) to its addresses, rather than give --url; " +
				"a kept token goes only to the control plane it was minted for. For " + inv.product.Name + ", leave both out."}
	}
	if session := inv.env.Getenv("SNAPHOP_AGENT_SESSION"); session != "" {
		bound := pl.mcp + "/" + inv.product.Slug
		switch {
		case !sessionShape.MatchString(session):
			return mcp.Credential{}, &Problem{Code: "INVALID_AGENT_SESSION", Message: "$SNAPHOP_AGENT_SESSION is not an agent session, ses_ and the rest.",
				Hint: "Leave it as the VM's agent runner set it, or unset it to send a token instead."}, exitUsage
		case !pl.mcpSet || snapHopHost(pl.mcp):
			return mcp.Credential{}, &Problem{Code: "AGENT_SESSION_WITHOUT_PROXY",
				Message: "$SNAPHOP_AGENT_SESSION is set, but $SNAPHOP_MCP_URL does not name the host's proxy, so the session would go to " + pl.mcp + ", one of SnapHop's own hosts. Nothing was sent.",
				Hint:    "Set $SNAPHOP_MCP_URL to the proxy the VM reaches, http on a loopback address or https, as the VM's agent runner gives it."}, exitUsage
		case inv.endpoint != bound:
			return mcp.Credential{}, notFor("agent session", bound), exitUsage
		}
		inv.known = append(inv.known, session)
		return mcp.Session(session), nil, exitOK
	}
	envBound, problem := inv.envEndpoint(pl)
	if problem != nil {
		return mcp.Credential{}, problem, exitUsage
	}
	if raw := inv.env.Getenv("SNAPHOP_TOKEN_COMMAND"); raw != "" {
		if inv.endpoint != envBound {
			return mcp.Credential{}, notFor("token $SNAPHOP_TOKEN_COMMAND prints", envBound), exitUsage
		}
		token, problem, code := inv.tokenCommand(raw)
		if problem != nil {
			return mcp.Credential{}, problem, code
		}
		return inv.bearer(token), nil, exitOK
	}
	if token := inv.env.Getenv("SNAPHOP_TOKEN"); token != "" {
		switch {
		case !tokenShape.MatchString(token):
			return mcp.Credential{}, &Problem{Code: "INVALID_TOKEN", Message: "$SNAPHOP_TOKEN is not a SnapHop API token, sh_ and the rest. Nothing was sent.",
				Hint: "Set it to the whole token as " + DashboardURL + " showed it, with nothing around it."}, exitUsage
		case inv.endpoint != envBound:
			return mcp.Credential{}, notFor("token in $SNAPHOP_TOKEN", envBound), exitUsage
		}
		return inv.bearer(token), nil, exitOK
	}
	kept, problem, code := inv.kept(pl)
	switch {
	case problem != nil:
		return mcp.Credential{}, problem, code
	case kept == nil:
		return mcp.Credential{}, &Problem{Code: "NO_TOKEN", Message: "No token was given for " + inv.endpoint + ". Nothing was sent.", Hint: inv.tokenHint()}, exitUsage
	case inv.endpoint != kept.MCPURL+"/"+inv.product.Slug:
		return mcp.Credential{}, notFor("kept token for "+kept.Workspace, kept.MCPURL+"/"+inv.product.Slug), exitUsage
	}
	token, problem := inv.secret(*kept)
	if problem != nil {
		return mcp.Credential{}, problem, exitFailure
	}
	return inv.bearer(token), nil, exitOK
}

func (inv *invocation) bearer(token string) mcp.Credential {
	inv.known = append(inv.known, token)
	inv.header = true
	return mcp.Bearer(token)
}

// source says where a command's credential would come from, without reading or running anything.
func (inv *invocation) source() string {
	switch {
	case inv.env.Getenv("SNAPHOP_AGENT_SESSION") != "":
		return sourceSession
	case inv.env.Getenv("SNAPHOP_TOKEN_COMMAND") != "":
		return sourceCommand
	case inv.env.Getenv("SNAPHOP_TOKEN") != "":
		return sourceToken
	}
	return sourceNone
}

// tokenCommand runs $SNAPHOP_TOKEN_COMMAND's program for one token: directly, with no shell, for at
// most ProgramTimeout. Its output is read up to 4 KiB, and must be one token and at most a newline.
// Its standard error may hold a secret, so it is discarded, and a failure says only that it failed and
// how it ended.
func (inv *invocation) tokenCommand(raw string) (string, *Problem, int) {
	var argv []string
	if err := json.Unmarshal([]byte(raw), &argv); err != nil || len(argv) == 0 || argv[0] == "" {
		return "", &Problem{Code: "INVALID_TOKEN_COMMAND", Message: "$SNAPHOP_TOKEN_COMMAND is not a JSON array of a program and its arguments. Nothing was run.",
			Hint: `Give it as ["program", "argument", ...], such as ["snaphop-agent-key", "token"]. No shell reads it.`}, exitUsage
	}
	ctx, cancel := context.WithTimeout(inv.ctx, inv.env.programTimeout)
	defer cancel()
	out, err := inv.env.program(ctx, argv, nil, maxTokenCommandOutput)
	failed := func(message string, status *int) (string, *Problem, int) {
		return "", &Problem{Code: "TOKEN_COMMAND_FAILED", Message: "$SNAPHOP_TOKEN_COMMAND's program " + message + ". Nothing was sent.", ExitStatus: status,
			Hint: "Run it yourself to see why; this program never shows what it wrote to standard error, which may hold a secret."}, exitFailure
	}
	var exit *exec.ExitError
	token := strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")
	switch {
	case ctx.Err() != nil:
		return failed(fmt.Sprintf("did not finish within %s", inv.env.programTimeout), nil)
	case errors.As(err, &exit):
		status := exit.ExitCode()
		return failed(fmt.Sprintf("exited with status %d", status), &status)
	case errors.Is(err, errOutputTooLarge):
		return failed("printed more than 4 KiB", nil)
	case err != nil:
		return failed("could not be run", nil)
	case !tokenShape.MatchString(token):
		inv.known = append(inv.known, token)
		return failed("printed something other than one SnapHop API token", nil)
	}
	return token, nil, exitOK
}

// store is the file that records kept tokens.
func (inv *invocation) store() (credentials.Store, error) {
	path, err := credentials.DefaultPath(inv.env.ConfigDir)
	return credentials.Store{Path: path, Wait: inv.env.lockWait, Exposed: inv.env.exposed}, err
}

// state reads what is kept, and says so when the file could be read by others and was made private.
func (inv *invocation) state() (credentials.State, *Problem) {
	store, err := inv.store()
	var state credentials.State
	if err == nil {
		if found := store.Secure(); found != "" {
			inv.warn(Problem{Code: "CREDENTIALS_FILE_EXPOSED", Message: found + ".", Hint: "Revoke any token kept in it on " + DashboardURL + " if others may have read it."})
		}
		state, err = store.Load()
	}
	if err != nil {
		return state, &Problem{Code: "CREDENTIALS_UNREADABLE", Message: "Cannot read the kept tokens: " + err.Error() + ".",
			Hint: "Fix or remove the file, then sign in again with `snaphop auth login --with-token`."}
	}
	return state, nil
}

// kept is the kept token for the workspace --workspace names, or else the active one, on this plane.
func (inv *invocation) kept(pl plane) (*credentials.Token, *Problem, int) {
	workspace := *inv.strings["workspace"]
	if workspace != "" && !workspaceShape.MatchString(workspace) {
		return nil, &Problem{Code: "INVALID_WORKSPACE", Message: fmt.Sprintf("--workspace %q is not a workspace's id, ws_ and the rest.", workspace),
			Hint: "Run `snaphop workspace list` for the workspaces with kept tokens."}, exitUsage
	}
	state, problem := inv.state()
	if problem != nil {
		return nil, problem, exitFailure
	}
	workspace = or(workspace, state.Active)
	if i := state.Find(workspace, pl.mcp, pl.api); workspace != "" && i >= 0 {
		return &state.Tokens[i], nil, exitOK
	}
	if *inv.strings["workspace"] != "" {
		return nil, &Problem{Code: "NOT_SIGNED_IN", Message: "No token is kept for " + workspace + " on " + pl.mcp + ".",
			Hint: "Run `snaphop workspace list`, or keep one with `snaphop auth login --with-token --workspace " + workspace + "`."}, exitUsage
	}
	return nil, nil, exitOK
}

// secret is a kept token itself, from the keychain or the file.
func (inv *invocation) secret(kept credentials.Token) (string, *Problem) {
	token := kept.Secret
	var err error
	hint := "Sign in again with `snaphop auth login --with-token --workspace " + kept.Workspace + "`, or set $SNAPHOP_TOKEN."
	if kept.Storage != credentials.StorageFile {
		var chain keychain
		if chain, _ = inv.keychain(); chain == nil || chain.name() != kept.Storage {
			err = errors.New("it is in " + kept.Storage + ", which cannot be reached here")
		} else if token, err = chain.load(inv.ctx, account(kept)); err != nil {
			hint += " " + oldItems(kept)
		}
	}
	if err == nil && !tokenShape.MatchString(token) {
		err = errors.New("what is kept is not a token")
	}
	if err != nil {
		return "", &Problem{Code: "KEPT_TOKEN_UNREADABLE", Message: "Cannot read the token kept for " + kept.Workspace + ": " + err.Error() + ". Nothing was sent.",
			Hint: hint}
	}
	inv.known = append(inv.known, token)
	return token, nil
}

// oldItems says where a token kept by an unreleased build of 0.10.0 may be, in an item named the way
// it named them, which this build never reads, and how to delete it.
func oldItems(kept credentials.Token) string {
	names := []string{kept.Workspace + "@" + kept.MCPURL, kept.Workspace + "@" + kept.MCPURL + " api=" + kept.APIURL}
	var commands []string
	for _, name := range names {
		commands = append(commands, "`security delete-generic-password -s "+keychainService+" -a "+shellQuote(name)+"` or `secret-tool clear service "+
			keychainService+" account "+shellQuote(name)+"`")
	}
	return "If an earlier build of snaphop 0.10.0 kept it, it is in an item named " + shellQuote(names[0]) + " or " + shellQuote(names[1]) +
		" of the service " + keychainService + ", which is never read: revoke its token on " + DashboardURL + ", and delete the item with " +
		strings.Join(commands, ", or ") + ", or in Credential Manager on Windows (" + keychainService + ":NAME)."
}

// shellQuote quotes a word for a POSIX shell.
func shellQuote(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

// account names a kept token in the keychain: its workspace, its MCP host and its API, as Find matches
// a kept token, so that no two kept tokens share an item, and a token read from an item is always
// the one kept for the API it is sent to. A space separates them, which no address serviceURL gives
// holds. A keychain may match names without regard to case, as the Windows Credential Manager does,
// so the name ends in the lowercase hex SHA-256 of the exact three, which differs for workspaces such as
// ws_Ab and ws_ab under any case folding. An item named as builds before this one named it is never read.
func account(kept credentials.Token) string {
	triple := kept.Workspace + "@" + kept.MCPURL + " api=" + kept.APIURL
	return triple + " sha256=" + fmt.Sprintf("%x", sha256.Sum256([]byte(triple)))
}

// removeCopy removes a kept token's item from the keychain, and warns when that fails, since the
// token may then still be read there by any program of this user.
func (inv *invocation) removeCopy(chain keychain, kept credentials.Token) {
	if err := chain.remove(inv.ctx, account(kept)); err != nil {
		inv.warn(Problem{Code: "KEYCHAIN_COPY_NOT_REMOVED", Message: "The token's item in " + chain.name() + " could not be removed: " + err.Error() + ".",
			Hint: "Remove the item named \"" + account(kept) + "\" of the service " + keychainService + " yourself, with your system's keychain tool."})
	}
}

func runAuth(inv *invocation) int {
	action := ""
	if len(inv.positional) == 1 {
		action = inv.positional[0]
	}
	switch action {
	case "login":
		return authLogin(inv)
	case "status":
		return authStatus(inv)
	case "logout":
		return authLogout(inv)
	}
	return inv.usage("UNKNOWN_ACTION", fmt.Sprintf("auth has no action %q.", action), "Use `auth login --with-token --workspace ws_...`, `auth status` or `auth logout`.")
}

// authLogin keeps a token read from standard input for a workspace, bound to the control plane the
// environment names. Browser sign-in comes with the control plane's flow for it (Stack ADR 0022,
// decision 5). A token received but not kept is revoked, exit status 6.
func authLogin(inv *invocation) int {
	if !inv.on("with-token") {
		return inv.usage("BROWSER_SIGN_IN_UNAVAILABLE", "Browser sign-in is not built yet: it comes with the control plane's flow for native clients.",
			"Create a token on "+DashboardURL+" (API tokens), then pipe it to `snaphop auth login --with-token --workspace ws_...`, or set $SNAPHOP_TOKEN.")
	}
	workspace := *inv.strings["workspace"]
	if !workspaceShape.MatchString(workspace) {
		return inv.usage("INVALID_WORKSPACE", "auth login needs --workspace, the id of the token's workspace, ws_ and the rest.",
			"Give the workspace's id as "+DashboardURL+" shows it. The control plane cannot yet tell this program which workspace a token is for.")
	}
	pl, problem := inv.plane()
	switch {
	case problem != nil:
		inv.report(*problem)
		return exitUsage
	case pl.api == "":
		return inv.usage("API_URL_REQUIRED", "$SNAPHOP_MCP_URL names another control plane, but $SNAPHOP_API_URL does not name its API, where a kept token is revoked. Nothing was kept.",
			"Set $SNAPHOP_API_URL to that control plane's API too.")
	}
	data, err := readLimited(inv.env.Stdin, maxTokenCommandOutput)
	token := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	inv.known = append(inv.known, token)
	switch {
	case err != nil && !errors.Is(err, errInputTooLarge):
		return inv.fail("INPUT_UNREADABLE", "Cannot read standard input: "+err.Error()+".", "Pipe the token to it, one line.")
	case err != nil || !tokenShape.MatchString(token):
		return inv.usage("INVALID_TOKEN", "Standard input is not one SnapHop API token, sh_ and the rest. Nothing was kept.",
			"Pipe the whole token as "+DashboardURL+" showed it, and nothing else, such as `snaphop auth login --with-token --workspace "+workspace+" < token-file`.")
	}
	kept := credentials.Token{Workspace: workspace, MCPURL: pl.mcp, APIURL: pl.api, Storage: credentials.StorageFile,
		KeptAt: inv.env.now().UTC().Format(time.RFC3339)}
	// The token kept before for this workspace and plane is read now, since the keychain item it may be
	// in is about to be replaced, and revoked once the new one is kept.
	previous, previousProblem := inv.previous(kept)
	chain, why := inv.keychain()
	if chain != nil {
		// A keychain's command line may say it kept what it did not, so the token is read back.
		err := chain.store(inv.ctx, account(kept), token)
		stored := err == nil
		if err == nil {
			var back string
			if back, err = chain.load(inv.ctx, account(kept)); err == nil && back != token {
				err = errors.New("it gave back something else")
			}
		}
		if err == nil {
			kept.Storage = chain.name()
		} else {
			// Whatever the keychain may hold for the account is removed, so that no copy is left
			// where auth logout would not look. A store that failed may have left nothing to remove,
			// so only a failed removal after a store that succeeded is reported.
			if stored {
				inv.removeCopy(chain, kept)
			} else {
				_ = chain.remove(inv.ctx, account(kept))
			}
			why = chain.name() + " did not keep it: " + err.Error()
		}
	}
	if kept.Storage == credentials.StorageFile {
		kept.Secret = token
	}
	store, err := inv.store()
	if err == nil {
		err = store.Update(func(state *credentials.State) error {
			if i := state.Find(kept.Workspace, kept.MCPURL, kept.APIURL); i >= 0 {
				state.Tokens[i] = kept
			} else {
				state.Tokens = append(state.Tokens, kept)
			}
			state.Active = workspace
			return nil
		})
	}
	if err != nil {
		if kept.Storage != credentials.StorageFile {
			inv.removeCopy(chain, kept)
		}
		revoked, _ := inv.revoke(pl.api, token)
		inv.report(Problem{Code: "TOKEN_NOT_KEPT", Message: "The token could not be kept: " + err.Error() + ".", Revoked: &revoked,
			Hint: map[bool]string{true: "It was revoked, so it can do nothing now. Fix the cause and sign in again with a new token.",
				false: "It could not be revoked, and stays valid until it expires: revoke it on " + DashboardURL + " (API tokens), fix the cause, and sign in again."}[revoked]})
		return exitNotKept
	}
	switch {
	case previousProblem != "":
		inv.warn(previousNotRevoked(workspace, previousProblem))
	case previous != "" && previous != token:
		if revoked, why := inv.revoke(pl.api, previous); !revoked {
			inv.warn(previousNotRevoked(workspace, why))
		}
	}
	if kept.Storage == credentials.StorageFile {
		inv.warn(Problem{Code: "CREDENTIALS_IN_FILE", Message: "The token is kept in " + store.Path + ", readable only by you, because " + why + ".",
			Hint: "Any program you run can read it, as it could read a keychain's. Tokens expire within a day by default; run `snaphop auth logout` when you are done."})
	}
	return inv.answerJSON(map[string]any{"workspace": workspace, "mcpUrl": pl.mcp, "apiUrl": pl.api, "storage": kept.Storage, "active": true})
}

// previous is the token kept before for this workspace and plane, if any, or why it cannot be read.
// It is read without holding the file's lock, since the keychain item it may be in is replaced
// outside the lock: two logins for the same workspace at once may each revoke this token, and leave
// the token of the one whose item was overwritten unrevoked. That needs a person to sign in twice at
// the same moment, and the token left is no longer kept anywhere and expires on its own, within a day
// by default.
func (inv *invocation) previous(kept credentials.Token) (string, string) {
	store, err := inv.store()
	var state credentials.State
	if err == nil {
		state, err = store.Load()
	}
	i := state.Find(kept.Workspace, kept.MCPURL, kept.APIURL)
	if err != nil || i < 0 {
		return "", ""
	}
	if token, problem := inv.secret(state.Tokens[i]); problem == nil {
		return token, ""
	}
	return "", "its token could not be read to revoke it"
}

// previousNotRevoked is the warning that a replaced token could not be revoked.
func previousNotRevoked(workspace, why string) Problem {
	return Problem{Code: "PREVIOUS_TOKEN_NOT_REVOKED", Message: "The new token is kept, but the one it replaced for " + workspace + " was not revoked: " + why + ".",
		Hint: "It stays valid until it expires. Revoke it on " + DashboardURL + " (API tokens) to end it now."}
}

// authStatus says which credential a command would send and where it comes from, never the credential.
func authStatus(inv *invocation) int {
	pl, problem := inv.plane()
	if problem != nil {
		inv.report(*problem)
		return exitUsage
	}
	answer := map[string]any{"source": inv.source(), "mcpUrl": pl.mcp, "apiUrl": nil, "workspace": nil, "introspection": false}
	if pl.api != "" {
		answer["apiUrl"] = pl.api
	} else {
		inv.warn(apiUnset())
	}
	if inv.env.Getenv("SNAPHOP_AGENT_SESSION") != "" {
		answer["mcpUrl"] = pl.mcp + " (the host's proxy)"
	}
	if answer["source"] == sourceNone {
		kept, problem, code := inv.kept(pl)
		if problem != nil {
			inv.report(*problem)
			return code
		}
		if kept != nil {
			answer["source"], answer["workspace"], answer["storage"], answer["keptAt"] = sourceKept, kept.Workspace, kept.Storage, kept.KeptAt
		}
	}
	return inv.answerJSON(answer)
}

// apiUnset is the warning that no API is named for another control plane.
func apiUnset() Problem {
	return Problem{Code: "API_URL_NOT_SET", Message: "$SNAPHOP_MCP_URL names another control plane, and $SNAPHOP_API_URL does not name its API, so nothing goes to " + DefaultAPIURL + ".",
		Hint: "Set $SNAPHOP_API_URL to that control plane's API to revoke its tokens on auth logout."}
}

// authLogout revokes the kept token and forgets it. A token that could not be revoked is still
// forgotten, and the error says it stays valid until it expires.
func authLogout(inv *invocation) int {
	pl, problem := inv.plane()
	if problem != nil {
		inv.report(*problem)
		return exitUsage
	}
	kept, problem, code := inv.kept(pl)
	switch {
	case problem != nil:
		inv.report(*problem)
		return code
	case kept == nil:
		return inv.usage("NOT_SIGNED_IN", "No token is kept for the active workspace on "+pl.mcp+".", "Run `snaphop workspace list` for the workspaces with kept tokens.")
	}
	revoked, why, code := false, "", exitOK
	token, problem := inv.secret(*kept)
	switch {
	case problem != nil:
		why, code = "its token could not be read to revoke it", exitFailure
	case pl.api == "":
		why, code = "$SNAPHOP_API_URL does not name this control plane's API", exitUsage
		inv.warn(apiUnset())
	default:
		revoked, why = inv.revoke(pl.api, token)
		if !revoked {
			code = exitTransport
		}
	}
	chain, _ := inv.keychain()
	switch {
	case kept.Storage == credentials.StorageFile:
	case chain != nil && chain.name() == kept.Storage:
		inv.removeCopy(chain, *kept)
	default:
		inv.warn(Problem{Code: "KEYCHAIN_COPY_NOT_REMOVED", Message: "The token is in " + kept.Storage + ", which cannot be reached here, so its item was not removed.",
			Hint: "The token may still be live: revoke it on " + DashboardURL + " (API tokens), and remove the item named \"" + account(*kept) + "\" of the service " +
				keychainService + " from " + kept.Storage + " where it can be reached."})
	}
	store, err := inv.store()
	if err == nil {
		err = store.Update(func(state *credentials.State) error {
			if i := state.Find(kept.Workspace, kept.MCPURL, kept.APIURL); i >= 0 {
				state.Tokens = append(state.Tokens[:i], state.Tokens[i+1:]...)
			}
			if state.Active == kept.Workspace {
				state.Active = ""
			}
			return nil
		})
	}
	if err != nil {
		return inv.fail("CREDENTIALS_UNWRITABLE", "The token was "+map[bool]string{true: "revoked", false: "not revoked"}[revoked]+", but cannot be forgotten: "+err.Error()+".",
			"Fix the file's directory, then run `snaphop auth logout` again.")
	}
	if !revoked {
		inv.report(Problem{Code: "TOKEN_NOT_REVOKED", Message: "The token was forgotten but not revoked: " + why + ".", Revoked: &revoked,
			Hint: "It stays valid until it expires. Revoke it on " + DashboardURL + " (API tokens) to end it now."})
		return code
	}
	return inv.answerJSON(map[string]any{"workspace": kept.Workspace, "revoked": true, "forgotten": true})
}

// revoke ends a token with DELETE /v1/token on the API it belongs to, as a bearer header with no Origin,
// following no redirect. A token the control plane no longer knows is ended already.
func (inv *invocation) revoke(api, token string) (bool, string) {
	ctx, cancel := inv.deadline()
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete, api+"/v1/token", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent(inv.env.Version))
	resp, err := inv.env.HTTP.Do(req)
	if err != nil {
		return false, "the request failed: " + inv.redactText(err.Error())
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusUnauthorized {
		return true, ""
	}
	return false, fmt.Sprintf("the control plane answered %d", resp.StatusCode)
}

func runWorkspace(inv *invocation) int {
	action := ""
	if len(inv.positional) > 0 {
		action = inv.positional[0]
	}
	state, problem := inv.state()
	switch {
	case action != "list" && action != "use":
		return inv.usage("UNKNOWN_ACTION", fmt.Sprintf("workspace has no action %q.", action), "Use `workspace list` or `workspace use ws_...`.")
	case (action == "list") != (len(inv.positional) == 1):
		return inv.usage("UNEXPECTED_ARGUMENT", "workspace list takes nothing more, and workspace use takes one workspace's id.", "Run `snaphop help workspace`.")
	case problem != nil:
		inv.report(*problem)
		return exitFailure
	case action == "list":
		list := []map[string]any{}
		for _, kept := range state.Tokens {
			list = append(list, map[string]any{"workspace": kept.Workspace, "mcpUrl": kept.MCPURL, "apiUrl": kept.APIURL,
				"storage": kept.Storage, "keptAt": kept.KeptAt, "active": kept.Workspace == state.Active})
		}
		var active any
		if state.Active != "" {
			active = state.Active
		}
		return inv.answerJSON(map[string]any{"active": active, "workspaces": list})
	}
	workspace := inv.positional[1]
	held := false
	for _, kept := range state.Tokens {
		held = held || kept.Workspace == workspace
	}
	if !held {
		return inv.usage("NOT_SIGNED_IN", fmt.Sprintf("No token is kept for %q.", workspace),
			"Run `snaphop workspace list`, or keep one with `snaphop auth login --with-token --workspace ws_...`.")
	}
	store, _ := inv.store()
	if err := store.Update(func(state *credentials.State) error { state.Active = workspace; return nil }); err != nil {
		return inv.fail("CREDENTIALS_UNWRITABLE", "Cannot record the active workspace: "+err.Error()+".", "Fix the file's directory and try again.")
	}
	return inv.answerJSON(map[string]any{"active": workspace})
}
