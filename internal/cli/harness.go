package cli

// harnessMarker is an environment variable an agent harness sets for the commands it runs.
type harnessMarker struct {
	env, harness string
}

// harnessMarkers recognize agent harnesses, so that an agent gets the agent format of listings even
// when it runs commands in a pseudo-terminal. The first match wins. Claude Code, opencode, Codex
// and Hermes markers were checked against the harness (its environment, binary or source); Gemini
// CLI and Cursor agent follow their documentation and were not run. --plain or TAMX_PLAIN=1 covers the rest.
var harnessMarkers = []harnessMarker{
	{"CLAUDECODE", "claude"}, // Claude Code sets CLAUDECODE=1 for its shell commands
	// Codex CLI: CODEX_SANDBOX is set only for commands run inside its sandbox ("seatbelt" on
	// macOS); CODEX_THREAD_ID is found in the Codex binary, not checked in its docs. Codex run
	// with the sandbox off may set neither: set TAMX_PLAIN=1 there.
	{"CODEX_SANDBOX", "codex"},
	{"CODEX_THREAD_ID", "codex"},
	{"OPENCODE", "opencode"},        // opencode sets OPENCODE=1 (and AGENT=1) for its shell tool
	{"GEMINI_CLI", "gemini"},        // Gemini CLI sets GEMINI_CLI=1 for its shell tool
	{"CURSOR_AGENT", "cursor"},      // Cursor's agent CLI sets CURSOR_AGENT=1
	{"HERMES_SESSION_ID", "hermes"}, // Hermes passes its session id to terminal commands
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
