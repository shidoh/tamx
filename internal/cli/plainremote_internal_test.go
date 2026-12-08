package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlainRemoteServer(t *testing.T) {
	for url, want := range map[string]bool{
		"http://tamx.example.com":    true,
		"http://10.0.0.5:8443":       true,
		"https://tamx.example.com":   false,
		"http://127.0.0.1:8443":      false,
		"http://localhost:8443":      false,
		"http://[::1]:8443":          false,
		"HTTP://Tamx.Example.com/x/": true,
	} {
		require.Equal(t, want, plainRemote(url), url)
	}
}
