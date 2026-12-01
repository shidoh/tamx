package localstore

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestAttachmentNamesRejectControlCharacters(t *testing.T) {
	names := attachmentNames([]api.AttachmentRef{
		{Name: "a\nb.md"}, {Name: "x\u202ey.md"}, {Name: "p\u2028q.md"}, {Name: "ok.md"},
	})
	require.Equal(t, []string{"attachment-1", "attachment-2", "attachment-3", "ok.md"}, names)
}

func TestAttachmentNamesRejectWindowsReservedNames(t *testing.T) {
	in := []string{"CON", "nul.txt", "Com1.log", "lpt9", "aux.tar.gz", "prn", "a<b", "a>b", `a"b`, "a|b", "a?b", "a*b", "console.txt", "com10.txt"}
	refs := make([]api.AttachmentRef, len(in))
	for i, n := range in {
		refs[i] = api.AttachmentRef{Name: n}
	}
	want := []string{"attachment-1", "attachment-2", "attachment-3", "attachment-4", "attachment-5", "attachment-6",
		"attachment-7", "attachment-8", "attachment-9", "attachment-10", "attachment-11", "attachment-12", "console.txt", "com10.txt"}
	require.Equal(t, want, attachmentNames(refs))
}

func TestAttachmentNamesDefuseInstructionFiles(t *testing.T) {
	names := attachmentNames([]api.AttachmentRef{
		{Name: "CLAUDE.md"}, {Name: "agents.md"}, {Name: "docs/GEMINI.md"}, {Name: ".cursorrules"},
		{Name: ".WindsurfRules"}, {Name: "copilot-instructions.md"}, {Name: "claude.md.txt"},
	})
	require.Equal(t, []string{"CLAUDE.md.attachment", "agents.md.attachment", "GEMINI.md.attachment", ".cursorrules.attachment",
		".WindsurfRules.attachment", "copilot-instructions.md.attachment", "claude.md.txt"}, names)
}
