package server

import (
	"log/slog"
	"net"
	"strings"
)

// logStartup logs what the server is about to serve, and warns when tokens and letters would
// cross the network unencrypted.
func logStartup(log *slog.Logger, cfg Config) {
	log.Info("starting tamx server", "listen", cfg.Listen, "team", cfg.Team, "tls", cfg.TLSEnabled(),
		"data_dir", cfg.DataDir, "version", Version)
	if !cfg.TLSEnabled() && !isLoopbackListen(cfg.Listen) {
		log.Warn("serving plain HTTP on a non-loopback address; use TLS or a reverse proxy", "listen", cfg.Listen)
	}
}

// isLoopbackListen reports whether the listen address accepts only local connections.
// An empty host means every interface.
func isLoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		host = listen
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
