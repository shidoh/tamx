package mcpserver_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/mcpserver"
)

func TestServerInfoVersion(t *testing.T) {
	old := mcpserver.Version
	mcpserver.Version = "1.2.3"
	t.Cleanup(func() { mcpserver.Version = old })
	e := newEnv(t)
	s := e.session(t, "me")
	require.Equal(t, "1.2.3", s.InitializeResult().ServerInfo.Version)
}
