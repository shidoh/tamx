package server

import (
	"net/http"
	"time"

	"github.com/shidoh/tamx/internal/store"
)

const (
	auditPath  = adminPrefix + "audit"
	auditTab   = "audit"
	auditLimit = 100
	// auditTimeLayout shows an entry's time in the server's local zone, to the minute.
	auditTimeLayout = "2006-01-02 15:04"
)

type auditBody struct{ Entries []auditRow }

type auditRow struct{ Time, Actor, Action, Target, Detail string }

// webAuditRoutes registers the audit page, for administrators only.
func (s *server) webAuditRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auditPath, s.web(s.webAdmin(s.handleAuditPage)))
}

// handleAuditPage lists the latest audit entries, newest first.
func (s *server) handleAuditPage(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	entries, err := s.st.Audit(r.Context(), auditLimit)
	if err != nil {
		s.webFail(w, r, err)
		return
	}
	rows := make([]auditRow, len(entries))
	for i, e := range entries {
		rows[i] = auditRow{Time: e.Time.In(time.Local).Format(auditTimeLayout), Actor: e.Actor,
			Action: e.Action, Target: e.Target, Detail: e.Detail}
	}
	d := signedInPage(u, sess, "Audit", auditTab)
	d.Body = auditBody{Entries: rows}
	s.render(w, r, http.StatusOK, "audit", d)
}
