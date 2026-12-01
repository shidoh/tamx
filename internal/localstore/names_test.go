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
