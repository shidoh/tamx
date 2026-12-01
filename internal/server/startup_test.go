package server

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStartupLog(t *testing.T) {
	cases := []struct {
		listen string
		tls    bool
		warn   bool
	}{
		{"127.0.0.1:8080", false, false},
		{"localhost:8080", false, false},
		{"[::1]:8080", false, false},
		{":8080", false, true},
		{"0.0.0.0:8080", false, true},
		{"192.0.2.10:8080", false, true},
		{"0.0.0.0:8443", true, false},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		log, err := NewLogger("text", &buf)
		require.NoError(t, err)
		cfg := Config{Listen: c.listen, Team: "corp", DataDir: "/srv/tamx"}
		if c.tls {
			cfg.TLSCert, cfg.TLSKey = "c.pem", "k.pem"
		}
		logStartup(log, cfg)
		out := buf.String()
		require.Contains(t, out, "listen="+c.listen, c.listen)
		require.Contains(t, out, "team=corp")
		require.Contains(t, out, "data_dir=/srv/tamx")
		require.Contains(t, out, "version=")
		require.Contains(t, out, "tls=", c.listen)
		if c.warn {
			require.Contains(t, out, "level=WARN", c.listen)
			require.Contains(t, out, "plain HTTP on a non-loopback address")
		} else {
			require.NotContains(t, out, "level=WARN", c.listen)
		}
	}
}
