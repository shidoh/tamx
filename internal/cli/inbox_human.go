package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// formatHumanInbox renders an inbox for a person: the folder and its counts, then one aligned row
// per letter numbered as the agent format numbers it, then the accounts that did not answer.
func formatHumanInbox(hs []accounts.Header, sum mcpserver.Summary, failed []accounts.Failure, self []string, now time.Time, w int, st human.Styles) string {
	if len(hs) == 0 && len(failed) == 0 {
		return "No letters."
	}
	plain := make([]api.Header, len(hs))
	var addrs []string
	for i, h := range hs {
		plain[i] = h.Header
		addrs = append(addrs, human.LetterAddresses(h.Header)...)
	}
	sh := human.NewShortener(addrs).WithSelf(self...)
	dirWidth := human.DirectionWidth(plain, sh, w)
	lines := []string{fmt.Sprintf("%s: %d %s, %d unread", field(sum.Folder), sum.Total, pluralWord(sum.Total, "letter"), sum.Unread)}
	for i, h := range plain {
		lines = append(lines, human.InboxRow(h, i+1, dirWidth, sh, now, w, st))
	}
	if len(failed) > 0 {
		lines = append(lines, mcpserver.FormatUnavailable(failed))
	}
	return strings.Join(lines, "\n")
}

// showHumanList prints a listing for a person and remembers it as showList does.
func showHumanList(cmd *cobra.Command, s session, mode outputMode, folder, text string, hs []accounts.Header) error {
	if s.listErr != nil {
		return s.listErr
	}
	if err := mode.print(cmd, text); err != nil {
		return err
	}
	if len(hs) == 0 {
		return nil
	}
	return saveList(s.listPath, newWorkList(folder, hs))
}
