package cli

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/human"
)

const (
	// plainFlag and plainEnv ask for the agent format on a terminal: an agent harness that runs
	// commands in a pseudo-terminal sets TAMX_PLAIN=1 once.
	plainFlag = "plain"
	plainEnv  = "TAMX_PLAIN"
	// noColorEnv turns colour off (https://no-color.org) and keeps the layout for people.
	noColorEnv = "NO_COLOR"
)

// outputMode says whether a listing is printed for a person (Human: aligned, short addresses,
// colour) or in the agent format, which never changes. profile is how colour is downsampled.
type outputMode struct {
	Human   bool
	Styles  human.Styles
	profile colorprofile.Profile
}

// outputMode is the mode of cmd: for a person only when stdout is a terminal and neither
// --plain nor TAMX_PLAIN (other than "0") asks for the agent format.
func (d Deps) outputMode(cmd *cobra.Command) outputMode {
	getenv := d.getenv()
	plain, _ := cmd.Flags().GetBool(plainFlag)
	if v := getenv(plainEnv); v != "" && v != "0" {
		plain = true
	}
	// A known agent harness reads the agent format, even from a pseudo-terminal.
	if harness(getenv) != "" {
		plain = true
	}
	if plain || !d.stdoutIsTerminal() {
		return outputMode{Styles: human.PlainStyles(), profile: colorprofile.NoTTY}
	}
	return outputMode{Human: true, Styles: human.NewStyles(), profile: d.colorProfile(getenv)}
}

// colorProfile is the colour the terminal on stdout shows: none with NO_COLOR, else what the
// terminal reports; a Stdout that is not a file (a test) gets the 16 basic colours.
func (d Deps) colorProfile(getenv func(string) string) colorprofile.Profile {
	if getenv(noColorEnv) != "" {
		return colorprofile.Ascii
	}
	if f, ok := d.Stdout.(*os.File); ok {
		return colorprofile.Detect(f, os.Environ())
	}
	return colorprofile.ANSI
}

// selfTimeout bounds asking an account's server who the user is: a listing waits for no more.
const selfTimeout = 3 * time.Second

// selfNames are the user names of the accounts named, asked from their servers at once; an
// account that does not answer within selfTimeout is left out, and its own letters then read
// "you" only as their Sent copies.
func (s session) selfNames(ctx context.Context, accountNames []string) []string {
	want := map[string]bool{}
	for _, n := range accountNames {
		want[n] = true
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		names []string
	)
	for _, e := range s.set.All() {
		if !want[e.Account.Name] {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, selfTimeout)
			defer cancel()
			if me, err := e.Client.Me(ctx); err == nil {
				mu.Lock()
				names = append(names, me.Name)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return names
}

// listedAccounts are the accounts hs comes from.
func listedAccounts(hs []accounts.Header) []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range hs {
		if !seen[h.Account] {
			seen[h.Account] = true
			out = append(out, h.Account)
		}
	}
	return out
}

// stdoutIsTerminal reports whether a person reads stdout.
func (d Deps) stdoutIsTerminal() bool {
	if d.StdoutIsTerminal != nil {
		return d.StdoutIsTerminal()
	}
	f, ok := d.Stdout.(*os.File)
	return ok && isTerminal(f)
}

// print writes s and a newline, its colour downsampled to the mode's profile.
func (m outputMode) print(cmd *cobra.Command, s string) error {
	w := &colorprofile.Writer{Forward: cmd.OutOrStdout(), Profile: m.profile}
	_, err := fmt.Fprintln(w, s)
	return err
}
