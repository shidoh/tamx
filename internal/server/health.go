package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const (
	healthzPath   = "/healthz"
	readyzPath    = "/readyz"
	readyzTimeout = 2 * time.Second

	logFormatText = "text"
	logFormatJSON = "json"
)

type healthStatus struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// isProbe reports whether the path is a liveness or readiness probe (no auth, no API version check).
func isProbe(path string) bool { return path == healthzPath || path == readyzPath }

// handleHealthz answers while the process serves HTTP.
func (s *server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthStatus{Status: "ok"})
}

// handleReadyz checks that the database answers and the attachment directory accepts writes.
func (s *server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyzTimeout)
	defer cancel()
	if err := s.st.Ping(ctx); err != nil {
		s.notReady(w, "database", err)
		return
	}
	if err := s.blobs.CheckWritable(); err != nil {
		s.notReady(w, "blobs", err)
		return
	}
	writeJSON(w, http.StatusOK, healthStatus{Status: "ok"})
}

// notReady logs the error and answers with only the failing component: probes are unauthenticated.
func (s *server) notReady(w http.ResponseWriter, component string, err error) {
	s.log.Warn("not ready", "component", component, "err", err)
	writeJSON(w, http.StatusServiceUnavailable, healthStatus{Status: "not_ready", Reason: component})
}

func validateLogFormat(format string) error {
	switch format {
	case "", logFormatText, logFormatJSON:
		return nil
	}
	return fmt.Errorf("log_format must be %q or %q, got %q", logFormatText, logFormatJSON, format)
}

// NewLogger builds the server logger: "json" writes JSON lines to w, "text" (or empty) key=value lines.
func NewLogger(format string, w io.Writer) (*slog.Logger, error) {
	if err := validateLogFormat(format); err != nil {
		return nil, err
	}
	if format == logFormatJSON {
		return slog.New(slog.NewJSONHandler(w, nil)), nil
	}
	return slog.New(slog.NewTextHandler(w, nil)), nil
}
