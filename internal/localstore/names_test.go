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

// Regression: names that a case-insensitive filesystem opens as an instruction file,
// or as another attachment, must be caught under full case folding + NFC.
func TestAttachmentNamesFoldAliases(t *testing.T) {
	names := attachmentNames([]api.AttachmentRef{
		{Name: "agentſ.md"}, {Name: "data-s.txt"}, {Name: "data-ſ.txt"},
		{Name: "café.txt"}, {Name: "café.txt"}, {Name: "meſſage.md"},
	})
	require.Equal(t, []string{"agentſ.md.attachment", "data-s.txt", "data-ſ-2.txt",
		"café.txt", "café-2.txt", "message-attachment.md"}, names)
}

func TestAttachmentNamesExtendedInstructionFiles(t *testing.T) {
	in := []string{"CLAUDE.local.md", "AGENT.md", "AGENTS.override.md", ".clinerules", ".roorules",
		".goosehints", "CONVENTIONS.md", ".mcp.json", ".GIT", "CLAUDE.md.", "AGENTS.md  ", "notes.md"}
	refs := make([]api.AttachmentRef, len(in))
	for i, n := range in {
		refs[i] = api.AttachmentRef{Name: n}
	}
	want := []string{"CLAUDE.local.md.attachment", "AGENT.md.attachment", "AGENTS.override.md.attachment",
		".clinerules.attachment", ".roorules.attachment", ".goosehints.attachment", "CONVENTIONS.md.attachment",
		".mcp.json.attachment", ".GIT.attachment", "CLAUDE.md.attachment", "AGENTS.md.attachment", "notes.md"}
	require.Equal(t, want, attachmentNames(refs))
}

// Pre-publication review: more harnesses read instruction or configuration files from a directory.
func TestMoreHarnessFilesAreRenamed(t *testing.T) {
	for _, name := range []string{"opencode.json", "opencode.jsonc", "CRUSH.md", "QWEN.md", ".aider.conf.yml",
		".continuerules", ".envrc", ".cursorignore"} {
		require.True(t, isInstructionFile(name), name)
	}
}
