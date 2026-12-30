// Package cli implements the tamx command line.
package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/safetext"
	"github.com/shidoh/tamx/internal/update"
)

// Version is set from main via -ldflags -X main.version.
var Version = "dev"

// Deps are the external dependencies of the commands.
type Deps struct {
	// Stdin is read by `login --token -`; nil means os.Stdin.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// ConfigPath overrides the client config location; empty means config.Path().
	ConfigPath string
	// HTTP is the client used for API calls; nil means a client without a global timeout.
	HTTP *http.Client
	// Executable is the binary self-update replaces; empty means the running one.
	Executable string
	// Getenv reads the environment (which agent harness runs the CLI); nil means os.Getenv.
	Getenv func(string) string
	// StdinIsTerminal reports whether a person answers prompts on stdin; nil checks os.Stdin
	// when Stdin is nil, and is false for any other Stdin.
	StdinIsTerminal func() bool
	// StdoutIsTerminal reports whether a person reads stdout, which picks the human format of
	// listings; nil checks Stdout when it is a file, and is false for any other Stdout.
	StdoutIsTerminal func() bool
	// updates remembers the servers' versions for the update notice; NewRoot sets it.
	updates *update.Recorder
}

// NewRoot builds the root command.
func NewRoot(deps Deps) *cobra.Command {
	deps = withRecorder(deps)
	root := &cobra.Command{Use: "tamx", SilenceUsage: true, SilenceErrors: true}
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	if deps.Stdin != nil {
		root.SetIn(deps.Stdin)
	}
	root.PersistentFlags().String(accountFlag, "", "account from the client config (default: default_account)")
	root.PersistentFlags().Bool(plainFlag, false, "print listings in the agent format even on a terminal (also "+plainEnv+"=1)")
	root.AddCommand(
		newVersionCmd(deps),
		newLoginCmd(deps),
		newSendCmd(deps),
		newReplyCmd(deps),
		newInboxCmd(deps),
		newSearchCmd(deps),
		newPendingCmd(deps),
		newOwedCmd(deps),
		newCloseCmd(deps),
		newReopenCmd(deps),
		newTakeCmd(deps),
		newDropCmd(deps),
		newReadCmd(deps),
		newThreadCmd(deps),
		newThreadsCmd(deps),
		newWatchCmd(deps),
		newMoveCmd(deps),
		newDeleteCmd(deps),
		newRulesCmd(deps),
		newMuteCmd(deps),
		newIgnoreCmd(deps),
		newDirectoryCmd(deps),
		newMCPCmd(deps),
		newServeCmd(),
		newInitCmd(),
		newBackupCmd(),
		newHealthcheckCmd(),
		newAdminCmd(deps),
		newGroupCmd(deps),
		newTUICmd(deps),
		newSelfUpdateCmd(deps),
	)
	return root
}

// maxErrorRunes caps the error line: it may quote server text.
const maxErrorRunes = 300

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	return Run(Deps{Stdout: os.Stdout, Stderr: os.Stderr}, os.Args[1:])
}

// Run runs the CLI with args and returns the exit code. An error is printed as one cleaned
// line: it can quote text from a server (a JSON decode error quotes the offending key).
func Run(deps Deps, args []string) int {
	deps = withRecorder(deps)
	root := NewRoot(deps)
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if err != nil {
		fmt.Fprintln(deps.Stderr, "error:", safetext.Line(err.Error(), maxErrorRunes))
	}
	printNotice(deps, cmd)
	if err != nil {
		return 1
	}
	return 0
}
