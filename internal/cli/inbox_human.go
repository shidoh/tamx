package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// formatHumanInbox renders an inbox for a person: the folder and its counts, then one aligned row
// per letter led by its number (with its team when withTeam: several accounts), then the accounts
// that did not answer.
func formatHumanInbox(hs []accounts.Header, sum mcpserver.Summary, failed []accounts.Failure, self []string, withTeam bool, now time.Time, w int, st human.Styles) string {
	if len(hs) == 0 && len(failed) == 0 {
		return "No letters."
	}
	plain := make([]api.Header, len(hs))
	refs := make([]string, len(hs))
	var addrs []string
	for i, h := range hs {
		plain[i] = h.Header
		refs[i] = human.Ref(h.Team, h.ID, withTeam)
		addrs = append(addrs, human.LetterAddresses(h.Header)...)
	}
	refs = human.PadRefs(refs)
	sh := human.NewShortener(addrs).WithSelf(self...)
	dirWidth := human.DirectionWidth(plain, sh, w)
	count := fmt.Sprintf("%d %s", sum.Total, pluralWord(sum.Total, "letter"))
	if len(hs) < sum.Total {
		count = fmt.Sprintf("showing %d of %s", len(hs), count)
	}
	lines := []string{fmt.Sprintf("%s: %s, %d unread", field(sum.Folder), count, sum.Unread)}
	for i, h := range plain {
		lines = append(lines, human.InboxRow(h, refs[i], "", dirWidth, sh, now, w, st))
	}
	if len(failed) > 0 {
		lines = append(lines, mcpserver.FormatUnavailable(failed))
	}
	return strings.Join(lines, "\n")
}
