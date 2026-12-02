package cli

import (
	"fmt"
	"regexp"
)

// envListID names the listing a CLI caller keeps, when set: agents that share one config, or a
// harness tamx does not recognize, set it to keep their positions apart.
const envListID = "TAMX_LIST_ID"

// listIDPattern keeps a list id a plain file name part: no separators, no leading dot.
var listIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}$`)

// harnessMarker is an environment variable an agent harness sets for the commands it runs.
type harnessMarker struct {
	env, harness string
}

// harnessMarkers recognize agent harnesses, so that an agent's tamx inbox does not renumber the
// listing of the person at the same machine. The first match wins. Claude Code, opencode, Codex
// and Hermes markers were checked against the harness (its environment, binary or source); Gemini
// CLI and Cursor agent follow their documentation and were not run. TAMX_LIST_ID covers the rest.
var harnessMarkers = []harnessMarker{
	{"CLAUDECODE", "claude"}, // Claude Code sets CLAUDECODE=1 for its shell commands
	// Codex CLI: CODEX_SANDBOX is set only for commands run inside its sandbox ("seatbelt" on
	// macOS); CODEX_THREAD_ID is found in the Codex binary, not checked in its docs. Codex run
	// with the sandbox off may set neither: set TAMX_LIST_ID there.
	{"CODEX_SANDBOX", "codex"},
	{"CODEX_THREAD_ID", "codex"},
	{"OPENCODE", "opencode"},        // opencode sets OPENCODE=1 (and AGENT=1) for its shell tool
	{"GEMINI_CLI", "gemini"},        // Gemini CLI sets GEMINI_CLI=1 for its shell tool
	{"CURSOR_AGENT", "cursor"},      // Cursor's agent CLI sets CURSOR_AGENT=1
	{"HERMES_SESSION_ID", "hermes"}, // Hermes passes its session id to terminal commands
}

// listPath is where the last listing of the config at cfgPath is kept for this caller: a person
// keeps "<config>.last-list.json"; TAMX_LIST_ID picks "<config>.last-list.<id>.json"; a known
// agent harness keeps "<config>.last-list.agent-<harness>.json".
func listPath(cfgPath string, getenv func(string) string) (string, error) {
	id, err := listID(getenv)
	if err != nil {
		return "", err
	}
	if id == "" {
		return cfgPath + listFileSuffix, nil
	}
	return cfgPath + ".last-list." + id + ".json", nil
}

// listID returns the id of the caller's own listing; empty for the person's listing.
func listID(getenv func(string) string) (string, error) {
	if id := getenv(envListID); id != "" {
		if !listIDPattern.MatchString(id) {
			return "", fmt.Errorf("%s %q: want 1-64 letters, digits, '.', '_' or '-', not starting with '.'", envListID, id)
		}
		return id, nil
	}
	if h := harness(getenv); h != "" {
		return "agent-" + h, nil
	}
	return "", nil
}

// harness names the agent harness the CLI runs under; empty when none is recognized.
func harness(getenv func(string) string) string {
	for _, m := range harnessMarkers {
		if getenv(m.env) != "" {
			return m.harness
		}
	}
	return ""
}
