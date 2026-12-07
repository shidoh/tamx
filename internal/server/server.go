// Package server implements the tamx REST server.
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/blob"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
	"github.com/shidoh/tamx/internal/store/sqlite"
)

// Version is the server build version; the CLI sets it at startup.
var Version = "dev"

const (
	defaultMaxBody        = 64 << 10
	defaultMaxAttachment  = 50 << 20
	defaultMaxAttachments = 10
	// defaultMaxPendingUploads caps uploads a user has not attached to a letter yet.
	defaultMaxPendingUploads = 20
	// defaultMaxUserStorage caps the bytes one user holds: his letters' attachments and pending uploads.
	defaultMaxUserStorage = 1 << 30
	// unlimitedStorage in max_user_storage turns the storage quota off.
	unlimitedStorage = -1
	// jsonEscapeFactor is the worst-case growth of a body in JSON (a control or '<' byte becomes \u00XX).
	jsonEscapeFactor = 6
	// jsonHeadroom is extra room for the JSON envelope around the message body.
	jsonHeadroom      = 16 << 10
	idleTimeout       = 120 * time.Second
	dbFileName        = "tamx.db"
	blobDirName       = "blobs"
	shutdownTimeout   = 10 * time.Second
	readHeaderTimeout = 10 * time.Second
	// transferTimeout bounds reading a whole request and writing a whole answer. Attachments
	// are up to 50 MiB by default, so it is long enough for that on a slow link (~60 KB/s)
	// while still freeing connections of clients that stall forever.
	transferTimeout = 15 * time.Minute
	// staleTempAge is how old an unfinished upload file must be to be removed at start.
	staleTempAge = time.Hour
)

// Config is the server configuration (TOML).
type Config struct {
	Listen         string `toml:"listen"`
	DataDir        string `toml:"data_dir"`
	Team           string `toml:"team"`
	TLSCert        string `toml:"tls_cert"`
	TLSKey         string `toml:"tls_key"`
	MaxBody        int64  `toml:"max_body"`
	MaxAttachment  int64  `toml:"max_attachment"`
	MaxAttachments int    `toml:"max_attachments"`
	// MaxPendingUploads caps the uploads of one user not yet attached to a letter he sent.
	MaxPendingUploads int `toml:"max_pending_uploads"`
	// MaxUserStorage caps the bytes one user holds: distinct attachments of his existing
	// letters plus his uploads not sent yet. -1 means no limit.
	MaxUserStorage int64  `toml:"max_user_storage"`
	LogFormat      string `toml:"log_format"`
	// ClientsDir holds tamx binaries handed out for `tamx self-update` (VERSION and
	// tamx_<os>_<arch>.gz); empty means the server hands out none.
	ClientsDir string `toml:"clients_dir"`
	// AdminUI serves the admin web UI under /admin/; off by default.
	AdminUI bool `toml:"admin_ui"`
}

// TLSEnabled reports whether both TLS files are configured.
func (c Config) TLSEnabled() bool { return c.TLSCert != "" && c.TLSKey != "" }

// withDefaults returns a copy with zero limits replaced by the defaults.
func (c Config) withDefaults() Config {
	if c.MaxBody == 0 {
		c.MaxBody = defaultMaxBody
	}
	if c.MaxAttachment == 0 {
		c.MaxAttachment = defaultMaxAttachment
	}
	if c.MaxAttachments == 0 {
		c.MaxAttachments = defaultMaxAttachments
	}
	if c.MaxPendingUploads == 0 {
		c.MaxPendingUploads = defaultMaxPendingUploads
	}
	if c.MaxUserStorage == 0 {
		c.MaxUserStorage = defaultMaxUserStorage
	}
	if c.LogFormat == "" {
		c.LogFormat = logFormatText
	}
	return c
}

// LoadConfig reads a TOML config file and fills default limits.
func LoadConfig(path string) (Config, error) {
	var cfg Config
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return Config{}, fmt.Errorf("load config %s: %w", path, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return Config{}, fmt.Errorf("load config %s: unknown keys %v", path, keys)
	}
	if err := cfg.validateValues(); err != nil {
		return Config{}, fmt.Errorf("load config %s: %w", path, err)
	}
	return cfg.withDefaults(), nil
}

func (c Config) validateValues() error {
	switch {
	case c.MaxBody < 0:
		return errors.New("max_body must not be negative")
	case c.MaxAttachment < 0:
		return errors.New("max_attachment must not be negative")
	case c.MaxAttachments < 0:
		return errors.New("max_attachments must not be negative")
	case c.MaxPendingUploads < 0:
		return errors.New("max_pending_uploads must not be negative")
	case c.MaxUserStorage < unlimitedStorage:
		return fmt.Errorf("max_user_storage must be %d (no limit) or not negative, got %d", unlimitedStorage, c.MaxUserStorage)
	}
	return validateLogFormat(c.LogFormat)
}

func (c Config) validate() error {
	if err := c.validateValues(); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if c.DataDir == "" {
		return errors.New("config: data_dir is required")
	}
	if err := model.ValidateName(c.Team); err != nil {
		return fmt.Errorf("config: team: %w", err)
	}
	return nil
}

type server struct {
	cfg   Config
	st    store.Store
	blobs *blob.Store
	log   *slog.Logger
	// clients is nil when the server hands out no tamx binaries.
	clients *clientSet
	// pages holds the parsed admin web templates by name; nil when admin_ui is off.
	pages map[string]*template.Template
	// sessions holds the admin web sessions; nil when admin_ui is off.
	sessions *sessionStore
	// sleep waits out a failed admin web sign-in; tests replace it.
	sleep func(ctx context.Context, d time.Duration)
	// loc is the zone the admin web shows times in: time.Local; tests fix it.
	loc *time.Location
	// watch wakes the long-polls of GET /messages/watch on a send.
	watch *watchHub
}

// New builds the HTTP handler of the API that logs through slog.Default(). A clients_dir
// that cannot be loaded is logged and serves no binaries, as in Run.
func New(cfg Config, st store.Store, blobs *blob.Store) http.Handler {
	var clients *clientSet
	if cfg.ClientsDir != "" {
		var err error
		if clients, err = loadClients(cfg.ClientsDir); err != nil {
			slog.Error("not handing out tamx binaries", "err", err)
		}
	}
	return newHandler(cfg, st, blobs, slog.Default(), clients)
}

func newHandler(cfg Config, st store.Store, blobs *blob.Store, log *slog.Logger, clients *clientSet) http.Handler {
	return newServer(cfg, st, blobs, log, clients).handler()
}

// newServer builds the server state; tests may adjust it before calling handler.
func newServer(cfg Config, st store.Store, blobs *blob.Store, log *slog.Logger, clients *clientSet) *server {
	s := &server{cfg: cfg.withDefaults(), st: st, blobs: blobs, log: log, clients: clients, sleep: sleepCtx, loc: time.Local,
		watch: newWatchHub()}
	if s.cfg.AdminUI {
		s.pages = mustParsePages()
		s.sessions = newSessionStore(time.Now)
	}
	return s
}

// handler routes the API, and the admin web UI when it is on.
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	if s.cfg.AdminUI {
		// Exact /admin is ours too, so even its redirect carries the security headers.
		mux.Handle(strings.TrimSuffix(adminPrefix, "/"), webHeaders(http.RedirectHandler(adminPrefix, http.StatusSeeOther)))
		mux.Handle(adminPrefix, webHeaders(s.webMux()))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, api.CodeNotFound, "no such endpoint")
	})
	return s.logRequests(withServerVersion(s.checkAPIVersion(mux)))
}

// withServerVersion names the server's build version on every answer.
func withServerVersion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(api.ServerVersionHeader, Version)
		next.ServeHTTP(w, r)
	})
}

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+healthzPath, s.handleHealthz)
	mux.HandleFunc("GET "+readyzPath, s.handleReadyz)
	const p = "/api/v1"
	mux.HandleFunc("GET "+p+"/version", s.handleVersion)
	mux.HandleFunc("GET "+p+"/client", s.handleClientRelease)
	mux.HandleFunc("GET "+p+"/client/{os}/{arch}", s.handleClientBinary)
	mux.HandleFunc("GET "+p+"/me", s.authed(s.handleMe))
	mux.HandleFunc("GET "+p+"/directory", s.authed(s.handleDirectory))
	mux.HandleFunc("POST "+p+"/blobs", s.authed(s.handleBlobUpload))
	mux.HandleFunc("GET "+p+"/blobs/{sha}", s.authed(s.handleBlobDownload))
	mux.HandleFunc("POST "+p+"/messages", s.authed(s.handleSend))
	mux.HandleFunc("GET "+p+"/messages", s.authed(s.handleList))
	mux.HandleFunc("GET "+p+"/messages/watch", s.authed(s.handleWatch))
	mux.HandleFunc("POST "+p+"/messages/move", s.authed(s.handleMove))
	mux.HandleFunc("POST "+p+"/messages/delete", s.authed(s.handleDelete))
	mux.HandleFunc("GET "+p+"/messages/{id}", s.authed(s.handleGet))
	mux.HandleFunc("POST "+p+"/messages/{id}/read", s.authed(s.handleRead))
	mux.HandleFunc("POST "+p+"/threads/{id}/close", s.authed(s.handleCloseThread))
	mux.HandleFunc("POST "+p+"/threads/{id}/reopen", s.authed(s.handleReopenThread))
	mux.HandleFunc("POST "+p+"/threads/{id}/take", s.authed(s.handleTakeThread))
	mux.HandleFunc("POST "+p+"/threads/{id}/drop", s.authed(s.handleDropThread))
	mux.HandleFunc("GET "+p+"/rules", s.authed(s.handleRulesList))
	mux.HandleFunc("POST "+p+"/rules", s.authed(s.handleRulesAdd))
	mux.HandleFunc("DELETE "+p+"/rules/{id}", s.authed(s.handleRulesDelete))
	mux.HandleFunc("POST "+p+"/admin/users", s.admin(s.handleCreateUser))
	mux.HandleFunc("POST "+p+"/admin/users/{name}/token", s.admin(s.handleRotateToken))
	mux.HandleFunc("POST "+p+"/admin/groups", s.admin(s.handleCreateGroup))
	mux.HandleFunc("POST "+p+"/admin/groups/{group}/members/{user}", s.admin(s.handleAddMember))
	mux.HandleFunc("DELETE "+p+"/admin/groups/{group}/members/{user}", s.admin(s.handleRemoveMember))
	s.adminRoutes(mux, p)
	s.groupRoutes(mux, p)
}

type userHandler func(w http.ResponseWriter, r *http.Request, u store.User)

type endpointKey struct{}

// endpointOf returns the endpoint the request came from ("" when the client named none).
func endpointOf(r *http.Request) string {
	ep, _ := r.Context().Value(endpointKey{}).(string)
	return ep
}

// authed resolves the Bearer token to a user, records the endpoint named in the request, and calls h.
func (s *server) authed(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, api.CodeUnauthorized, "missing or malformed bearer token")
			return
		}
		u, err := s.st.UserByToken(r.Context(), token)
		if err != nil {
			s.fail(w, err)
			return
		}
		setLogUser(r, u.Name)
		if ep := r.Header.Get(api.EndpointHeader); ep != "" {
			if err := model.ValidateEndpoint(ep); err != nil {
				badRequest(w, "header %s: %v", api.EndpointHeader, err)
				return
			}
			evicted, err := s.st.TouchEndpoint(r.Context(), u.ID, ep)
			if err != nil {
				s.fail(w, err)
				return
			}
			if evicted != "" {
				s.log.Info("endpoint cap reached, evicted the endpoint seen least recently",
					"user", u.Name, "endpoint", ep, "evicted", evicted)
			}
			r = r.WithContext(context.WithValue(r.Context(), endpointKey{}, ep))
		}
		h(w, r, u)
	}
}

// admin is authed plus an administrator check.
func (s *server) admin(h userHandler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !isAdmin(u) {
			forbidden(w, "administrator rights required")
			return
		}
		h(w, r, u)
	})
}

func forbidden(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusForbidden, api.CodeForbidden, msg)
}

// checkAPIVersion rejects clients announcing an unsupported API version; an absent header is allowed.
// Probes, /api/v1/version and the client release are exempt (see versionExempt).
func (s *server) checkAPIVersion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.Header.Get(api.VersionHeader)
		if v != "" && v != strconv.Itoa(api.Version) && !versionExempt(r.URL.Path) {
			writeError(w, http.StatusUpgradeRequired, api.CodeAPIVersion, "upgrade tamx client")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// versionExempt reports whether path answers clients of any API version: probes, the version
// itself, and the client release, so an outdated tamx can still self-update to a matching one.
func versionExempt(path string) bool {
	return isProbe(path) || path == "/api/v1/version" ||
		path == "/api/v1/client" || strings.HasPrefix(path, "/api/v1/client/")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logUserKey holds a *string that authed and web fill with the caller's name for the request log.
type logUserKey struct{}

// setLogUser names the caller in the request log of r.
func setLogUser(r *http.Request, name string) {
	if slot, ok := r.Context().Value(logUserKey{}).(*string); ok {
		*slot = name
	}
}

// logRequests logs method, path, status, duration, the authenticated user's name and the
// remote address; never tokens, other headers, queries or bodies. Behind a reverse proxy the
// remote address is the proxy's. Successful probes are not logged: orchestrators call them
// every few seconds.
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		user := new(string)
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), logUserKey{}, user)))
		if rec.status == http.StatusOK && isProbe(r.URL.Path) {
			return
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration", time.Since(start).Round(time.Microsecond), "user", *user, "remote", remoteHost(r.RemoteAddr))
	})
}

// remoteHost strips the port from a remote address.
func remoteHost(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes an API error. Domain errors wrap sentinels named like the code ("not_found: group x"),
// so the code is stripped from the message: clients print "<code>: <message>".
func writeError(w http.ResponseWriter, status int, code, msg string) {
	msg = apiError{status, code, msg}.text()
	writeJSON(w, status, api.ErrorBody{Error: api.ErrorDetail{Code: code, Message: msg}})
}

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// fail maps a domain or storage error to an API error response.
func (s *server) fail(w http.ResponseWriter, err error) {
	e, ok := classifyError(err)
	switch {
	case !ok:
		s.log.Error("internal error", "err", err)
	case e.code == codeCanceled:
		s.log.Debug("request canceled", "err", err)
	}
	writeError(w, e.status, e.code, e.msg)
}

const (
	// statusClientClosed answers a request whose client went away (nginx's 499); nobody reads
	// it, but the access log shows the request was abandoned, not failed.
	statusClientClosed = 499
	codeCanceled       = "canceled"
)

// apiError is how a domain or storage error is answered: by the API as JSON, by the admin web
// as the text of an alert.
type apiError struct {
	status    int
	code, msg string
}

// text is the message without its "code: " prefix, as writeError sends it.
func (e apiError) text() string { return strings.Replace(e.msg, e.code+": ", "", 1) }

// classifyError maps err to its answer; ok is false for an unexpected error, answered as an
// internal error whose details stay in the log.
func classifyError(err error) (e apiError, ok bool) {
	var (
		unknown *store.UnknownRecipientsError
		tooBig  *http.MaxBytesError
		taken   *store.TakenError
	)
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// The server sets no deadline on request work, so this is the client gone away
		// (Ctrl-C on a watch, a client timeout): not a server fault, nothing to log.
		return apiError{statusClientClosed, codeCanceled, "request canceled"}, true
	case errors.As(err, &taken):
		return apiError{http.StatusConflict, api.CodeTaken, api.CodeTaken + ": " + taken.Error()}, true
	case errors.As(err, &unknown):
		return apiError{http.StatusUnprocessableEntity, api.CodeUnknownRecipients, unknown.Error()}, true
	case errors.As(err, &tooBig), errors.Is(err, blob.ErrTooLarge):
		return apiError{http.StatusRequestEntityTooLarge, api.CodeTooLarge, "request is too large"}, true
	case errors.Is(err, model.ErrUnknownTeam):
		return apiError{http.StatusBadRequest, api.CodeUnknownTeam, err.Error()}, true
	case errors.Is(err, store.ErrUnauthorized):
		return apiError{http.StatusUnauthorized, api.CodeUnauthorized, "token rejected: user is disabled or token is invalid"}, true
	case errors.Is(err, store.ErrGroupLetter):
		return apiError{http.StatusConflict, api.CodeGroupLetter, err.Error()}, true
	case errors.Is(err, store.ErrForbidden):
		return apiError{http.StatusForbidden, api.CodeForbidden, err.Error()}, true
	case errors.Is(err, store.ErrNotFound):
		return apiError{http.StatusNotFound, api.CodeNotFound, err.Error()}, true
	case errors.Is(err, store.ErrLastAdmin), errors.Is(err, store.ErrConflict):
		return apiError{http.StatusConflict, api.CodeConflict, err.Error()}, true
	case isBadRequest(err):
		return apiError{http.StatusBadRequest, api.CodeBadRequest, err.Error()}, true
	}
	return apiError{http.StatusInternalServerError, api.CodeInternal, "internal error"}, false
}

func isBadRequest(err error) bool {
	for _, target := range []error{
		store.ErrBadRule, store.ErrNoRecipients, store.ErrBadSelection, errBadParam,
		model.ErrBadName, model.ErrBadPostMode, model.ErrBadEndpoint, model.ErrBadFolder, model.ErrReservedFolder,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// badRequest writes a 400 with the given message.
func badRequest(w http.ResponseWriter, format string, args ...any) {
	writeError(w, http.StatusBadRequest, api.CodeBadRequest, fmt.Sprintf(format, args...))
}

// readJSON decodes a size-limited JSON request body into a value of type T.
func readJSON[T any](s *server, w http.ResponseWriter, r *http.Request) (T, bool) {
	return decodeJSON[T](s, w, r, false)
}

// readOptionalJSON is readJSON for a request whose fields are all optional: an empty body
// reads as the zero value.
func readOptionalJSON[T any](s *server, w http.ResponseWriter, r *http.Request) (T, bool) {
	return decodeJSON[T](s, w, r, true)
}

func decodeJSON[T any](s *server, w http.ResponseWriter, r *http.Request, emptyOK bool) (T, bool) {
	var v T
	r.Body = http.MaxBytesReader(w, r.Body, jsonEscapeFactor*s.cfg.MaxBody+jsonHeadroom)
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		if emptyOK && errors.Is(err, io.EOF) { // io.EOF only for no JSON at all; a cut body is ErrUnexpectedEOF
			return v, true
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.fail(w, err)
		} else {
			badRequest(w, "invalid JSON body: %v", err)
		}
		return v, false
	}
	return v, true
}

// Run serves the API until ctx is cancelled.
func Run(ctx context.Context, cfg Config) error {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return err
	}
	if cfg.Listen == "" {
		return errors.New("config: listen is required")
	}
	if err := cfg.checkTLS(); err != nil {
		return err
	}
	log, err := NewLogger(cfg.LogFormat, os.Stdout)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logStartup(log, cfg)
	db, err := openDB(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	blobs, err := blob.New(filepath.Join(cfg.DataDir, blobDirName), cfg.MaxAttachment)
	if err != nil {
		return err
	}
	if n, err := blobs.RemoveStaleTemps(staleTempAge, time.Now()); err != nil {
		log.Warn("removing stale upload files", "err", err)
	} else if n > 0 {
		log.Info("removed stale upload files", "count", n)
	}
	var clients *clientSet
	if cfg.ClientsDir != "" {
		// Handing out binaries is optional: a broken clients_dir must not keep mail down.
		if clients, err = loadClients(cfg.ClientsDir); err != nil {
			log.Warn("not handing out tamx binaries", "err", err)
		} else {
			log.Info("handing out tamx binaries", "version", clients.release.Version, "files", len(clients.release.Files))
		}
	}
	s := newServer(cfg, db, blobs, log, clients)
	srv := newHTTPServer(cfg, s.handler())
	// Shutdown waits for open requests: the long-polls of watches answer at once instead.
	srv.RegisterOnShutdown(s.watch.stop)

	errc := make(chan error, 1)
	go func() {
		if cfg.TLSEnabled() {
			errc <- srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			errc <- srv.ListenAndServe()
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// The data directory, the database and backups hold token hashes and every letter: they are
// owner-only, whatever the umask. Attachments are owner-only too (see package blob).
const (
	ownerDirPerm  = 0o700
	ownerFilePerm = 0o600
)

// openDB opens the server database and makes it and its WAL files private.
func openDB(cfg Config) (*sqlite.DB, error) {
	path := filepath.Join(cfg.DataDir, dbFileName)
	db, err := sqlite.Open(path, sqlite.WithTeam(cfg.Team))
	if err != nil {
		return nil, err
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, ownerFilePerm); err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = db.Close()
			return nil, fmt.Errorf("chmod %s: %w", p, err)
		}
	}
	return db, nil
}

func newHTTPServer(cfg Config, h http.Handler) *http.Server {
	return &http.Server{
		Addr: cfg.Listen, Handler: h,
		ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: transferTimeout, WriteTimeout: transferTimeout,
		IdleTimeout: idleTimeout,
	}
}

// checkTLS checks that the TLS files are set together and form a usable pair.
func (c Config) checkTLS() error {
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("config: tls_cert and tls_key must be set together")
	}
	if c.TLSEnabled() {
		if _, err := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey); err != nil {
			return fmt.Errorf("config: tls_cert/tls_key: %w", err)
		}
	}
	return nil
}

// Init creates the data directory, the database and the first administrator, and returns his token.
func Init(cfg Config, adminName string) (string, error) {
	if err := cfg.validate(); err != nil {
		return "", err
	}
	if err := cfg.checkTLS(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cfg.DataDir, ownerDirPerm); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	db, err := openDB(cfg)
	if err != nil {
		return "", err
	}
	defer db.Close()
	ctx := context.Background()
	users, _, err := db.Directory(ctx)
	if err != nil {
		return "", err
	}
	if len(users) > 0 {
		return "", errors.New("already initialised: users exist")
	}
	return db.CreateUser(ctx, 0, adminName, true)
}
