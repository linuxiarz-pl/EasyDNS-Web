package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/multiserver"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/telemetry"
	"path/filepath"
)

var Version = "0.7.0"

func New(cfg config.Config) (*Server, error) {
	a, err := newAuth(cfg)
	if err != nil {
		return nil, fmt.Errorf("panel auth: %w", err)
	}
	registry, err := multiserver.NewConfigured(cfg.MultiServer, cfg.MultiServerExplicit, cfg.AllowInsecureHTTP, cfg.NodesDir, cfg.APIURL, cfg.TokenFile, cfg.APISocket, cfg.APIToken)
	if err != nil {
		return nil, fmt.Errorf("multi-server registry: %w", err)
	}
	localName, localRole := cfg.LocalName, cfg.LocalRole
	if localName == "" {
		localName = "Local EasyDNS"
	}
	if localRole == "" {
		localRole = "primary"
	}
	if err := registry.ApplyEnvironment(localName, localRole, cfg.Servers); err != nil {
		return nil, fmt.Errorf("environment-managed servers: %w", err)
	}
	if cfg.RetentionDays == 0 {
		cfg.RetentionDays = 30
	}
	var db *statekv.DB
	if cfg.NodesDir != "" {
		db, err = statekv.Open(filepath.Join(cfg.NodesDir, "history.edkv"))
		if err != nil {
			return nil, fmt.Errorf("open durable history: %w", err)
		}
		db.Rewrite = telemetry.Recode()
		if err = registry.AttachStore(db, time.Duration(cfg.RetentionDays)*24*time.Hour); err != nil {
			db.Close()
			return nil, fmt.Errorf("restore durable history: %w", err)
		}
	}
	local, client, history := registry.Default()
	ts, err := loadTemplates()
	if err != nil {
		if db != nil {
			db.Close()
		}
		return nil, err
	}
	return &Server{cfg: cfg, api: client, telemetry: history, auth: a, templates: ts, nodes: registry, selectedNode: local, historyDB: db, retentionDays: cfg.RetentionDays}, nil
}
func (s *Server) Run(ctx context.Context) error {
	go s.nodes.Run(ctx)
	if s.historyDB != nil {
		go s.captureEvents(ctx)
		go s.compactHistory(ctx)
	}
	httpServer := &http.Server{Addr: s.cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 7 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 80 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		<-ctx.Done()
		down, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(down)
	}()
	slog.Info("EasyDNS UI started", "listen", s.cfg.Listen, "api_mode", func() string {
		if s.cfg.APISocket != "" {
			return "unix"
		}
		return "tcp"
	}())
	err := httpServer.ListenAndServe()
	if s.historyDB != nil {
		_ = s.historyDB.Close()
	}
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", staticHandler()))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginPost)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("easydns-ui: ok\n"))
	})
	mux.HandleFunc("/", s.authorized)
	return s.auth.headers(mux)
}
func (s *Server) authorized(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.auth.parseSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "POST" {
		// Apply the limit of this form before anything reads the body.
		r.Body = http.MaxBytesReader(w, r.Body, formLimit(r.URL.Path))
		if err := r.ParseForm(); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, fmt.Sprintf("The form is larger than the %d KiB allowed here. Nothing was saved.", tooLarge.Limit>>10), http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return
		}
	}
	if r.Method == "POST" && !s.auth.checkCSRF(r, sess) {
		http.Error(w, "Invalid CSRF token or Origin", http.StatusForbidden)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	csrf := s.auth.csrf(sess)
	ctx := context.WithValue(r.Context(), csrfKey{}, csrf)
	r = r.WithContext(ctx)
	view := *s // Request-local API / telemetry selection: never mutate shared Server.
	if s.nodes.Enabled() {
		id := "local"
		if c, err := r.Cookie(activeNodeCookie); err == nil {
			id = c.Value
		}
		node, client, history, ok := s.nodes.Get(id)
		if !ok {
			// A deleted/invalid selection must never silently redirect DNS writes
			// to the local server. This also makes a stale browser cookie visible.
			clearNodeCookie(w, s.auth.secureCookies(r))
			if r.Method == http.MethodPost && r.URL.Path != "/servers/select" && r.URL.Path != "/logout" && r.URL.Path != "/logout-all" && r.URL.Path != "/theme" && r.URL.Path != "/configuration/multi-server" {
				http.Error(w, "Selected server no longer exists. No DNS operation was performed. Choose a server on the Servers page.", http.StatusConflict)
				return
			}
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				redirect(w, r, "/servers?notice=server-selection-expired")
				return
			}
			node, client, history = s.nodes.Default()
		}
		view.selectedNode, view.api, view.telemetry = node, client, history
	}
	view.dispatch(w, r)
}
func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/logout" && r.Method == "POST":
		if sess, ok := s.auth.parseSession(r); ok {
			s.endSession(w, r, s.auth.sessions.revoke(sess))
			return
		}
		s.endSession(w, r, nil)
	case r.URL.Path == "/logout-all" && r.Method == "POST":
		s.endSession(w, r, s.auth.sessions.revokeAll())
	case r.URL.Path == "/theme" && r.Method == "POST":
		s.themeSave(w, r)
	case r.URL.Path == "/servers" && r.Method == "GET":
		if !s.nodes.Enabled() {
			redirect(w, r, "/configuration?notice=server-inventory-disabled#multi-server-preference")
		} else {
			s.serversOverview(w, r)
		}
	case r.URL.Path == "/servers/new" && r.Method == "GET" && s.nodes.Enabled():
		s.serverNewForm(w, r)
	case r.URL.Path == "/servers" && r.Method == "POST" && s.nodes.Enabled():
		s.serverCreate(w, r)
	case r.URL.Path == "/servers/select" && r.Method == "POST" && s.nodes.Enabled():
		s.serverSelect(w, r)
	case r.URL.Path == "/servers/compare" && r.Method == "GET" && s.nodes.Enabled():
		s.serverCompare(w, r)
	case strings.HasPrefix(r.URL.Path, "/servers/") && s.nodes.Enabled():
		s.serverAction(w, r)
	case r.URL.Path == "/" && r.Method == "GET":
		s.overview(w, r)
	case r.URL.Path == "/ui/telemetry" && r.Method == "GET":
		s.telemetryJSON(w, r)
	case r.URL.Path == "/zones" && r.Method == "GET":
		s.zones(w, r)
	case r.URL.Path == "/zones/new" && r.Method == "GET":
		s.zoneCreateForm(w, r, false)
	case r.URL.Path == "/zones/import" && r.Method == "GET":
		s.zoneCreateForm(w, r, true)
	case r.URL.Path == "/zones/secondary" && r.Method == "GET":
		s.zoneSecondaryForm(w, r)
	case r.URL.Path == "/zones" && r.Method == "POST":
		s.zoneCreate(w, r)
	case r.URL.Path == "/query" && r.Method == "GET":
		s.query(w, r)
	case r.URL.Path == "/upstreams" && r.Method == "GET":
		s.upstreams(w, r)
	case r.URL.Path == "/upstreams/new" && r.Method == "GET":
		s.upstreamForm(w, r)
	case r.URL.Path == "/upstreams" && r.Method == "POST":
		s.upstreamCreate(w, r)
	case strings.HasPrefix(r.URL.Path, "/upstreams/"):
		s.upstreamAction(w, r)
	case r.URL.Path == "/policies" && r.Method == "GET":
		s.policies(w, r)
	case r.URL.Path == "/policies" && r.Method == "POST":
		s.policiesSave(w, r)
	case r.URL.Path == "/views" && r.Method == "GET":
		s.policiesReadOnly(w, r, "views")
	case r.URL.Path == "/views/new" && r.Method == "GET":
		s.viewForm(w, r, "")
	case strings.HasPrefix(r.URL.Path, "/views/"):
		s.viewAction(w, r)
	case r.URL.Path == "/views" && r.Method == "POST":
		s.viewSave(w, r)
	case r.URL.Path == "/acl" && r.Method == "GET":
		s.policiesReadOnly(w, r, "acl")
	case r.URL.Path == "/acl/new" && r.Method == "GET":
		s.aclForm(w, r, "")
	case strings.HasPrefix(r.URL.Path, "/acl/"):
		s.aclAction(w, r)
	case r.URL.Path == "/acl" && r.Method == "POST":
		s.aclSave(w, r)
	case r.URL.Path == "/rate-limiting" && r.Method == "GET":
		s.policiesReadOnly(w, r, "rate")
	case r.URL.Path == "/rate-limiting/edit" && r.Method == "GET":
		s.rateLimitForm(w, r)
	case r.URL.Path == "/rate-limiting" && r.Method == "POST":
		s.rateLimitSave(w, r)
	case r.URL.Path == "/rate-limiting/reset" && r.Method == "POST":
		s.rateLimitReset(w, r)
	case r.URL.Path == "/query-log" && r.Method == "GET":
		s.queryLogPage(w, r)
	case strings.HasPrefix(r.URL.Path, "/query-log/") && r.Method == "POST":
		s.queryLogAction(w, r)
	case r.URL.Path == "/activity" && r.Method == "GET":
		s.activity(w, r)
	case r.URL.Path == "/activity/allow" && r.Method == "POST":
		s.activityAllow(w, r)
	case r.URL.Path == "/policies/pause" && r.Method == "POST":
		s.pauseBlocking(w, r)
	case r.URL.Path == "/keys" && r.Method == "GET":
		s.keysPage(w, r, PageData{})
	case r.URL.Path == "/keys" && r.Method == "POST":
		s.keyCreate(w, r)
	case r.URL.Path == "/keys/rotate" && (r.Method == "GET" || r.Method == "POST"):
		s.keyAction(w, r, "rotate")
	case r.URL.Path == "/keys/delete" && (r.Method == "GET" || r.Method == "POST"):
		s.keyAction(w, r, "delete")
	case r.URL.Path == "/dnssec-exceptions" && r.Method == "GET":
		s.exceptionsPage(w, r, PageData{})
	case r.URL.Path == "/dnssec-exceptions" && r.Method == "POST":
		s.exceptionSave(w, r)
	case r.URL.Path == "/dnssec-exceptions/remove" && r.Method == "POST":
		s.exceptionRemove(w, r)
	case r.URL.Path == "/records" && r.Method == "GET":
		s.recordSearch(w, r)
	case r.URL.Path == "/records/replace" && (r.Method == "GET" || r.Method == "POST"):
		s.recordReplace(w, r)
	case r.URL.Path == "/policies/protection" && r.Method == "POST":
		s.protectionAction(w, r)
	case r.URL.Path == "/policies/clients/new" && r.Method == "GET":
		s.policyClientForm(w, r, "")
	case r.URL.Path == "/policies/clients" && r.Method == "POST":
		s.policyClientSave(w, r, "")
	case strings.HasPrefix(r.URL.Path, "/policies/clients/"):
		s.policyClientAction(w, r)
	case r.URL.Path == "/blocklists/sources/new" && r.Method == "GET":
		s.sourceForm(w, r, "")
	case r.URL.Path == "/blocklists/sources" && r.Method == "POST":
		s.sourceSave(w, r, "")
	case r.URL.Path == "/blocklists/refresh-all" && r.Method == "POST":
		s.sourcesRefreshAll(w, r)
	case strings.HasPrefix(r.URL.Path, "/blocklists/sources/"):
		s.sourceAction(w, r)
	case r.URL.Path == "/blocked" && r.Method == "GET":
		s.blocked(w, r)
	case r.URL.Path == "/blocklists/interval" && r.Method == "POST":
		s.listInterval(w, r)
	case r.URL.Path == "/blocklists" && r.Method == "GET":
		s.blocklists(w, r)
	case r.URL.Path == "/blocklists/new" && r.Method == "GET":
		s.blockForm(w, r)
	case r.URL.Path == "/blocklists" && r.Method == "POST":
		s.blockCreate(w, r)
	case strings.HasPrefix(r.URL.Path, "/blocklists/rules/"):
		s.blockRuleAction(w, r)
	case r.URL.Path == "/cache" && r.Method == "GET":
		s.cache(w, r)
	case r.URL.Path == "/cache/flush" && r.Method == "POST":
		s.cacheFlush(w, r)
	case r.URL.Path == "/metrics" && r.Method == "GET":
		s.metrics(w, r)
	case r.URL.Path == "/audit" && r.Method == "GET":
		s.audit(w, r)
	case r.URL.Path == "/status" && r.Method == "GET":
		s.status(w, r)
	case r.URL.Path == "/configuration" && r.Method == "GET":
		s.configuration(w, r)
	case r.URL.Path == "/configuration/diagnostics" && r.Method == "GET":
		s.apiDiagnostics(w, r)
	case r.URL.Path == "/configuration/multi-server" && r.Method == "POST":
		s.multiServerPreference(w, r)
	case r.URL.Path == "/configuration/reload" && r.Method == "POST":
		s.reload(w, r)
	case strings.HasPrefix(r.URL.Path, "/zones/"):
		s.zoneRouter(w, r)
	default:
		http.NotFound(w, r)
	}
}

type csrfKey struct{}

func csrf(r *http.Request) string {
	if v, ok := r.Context().Value(csrfKey{}).(string); ok {
		return v
	}
	return ""
}
func (s *Server) render(w http.ResponseWriter, r *http.Request, page, title, subtitle, active, breadcrumb string, d PageData) {
	t, ok := s.templates[page]
	if !ok {
		http.Error(w, "Missing template", http.StatusInternalServerError)
		return
	}
	alert, kind := notice(r.URL.Query().Get("notice"))
	if d.Success != "" {
		alert = d.Success
		kind = "ok"
	}
	if d.Error != "" {
		alert = d.Error
		kind = "danger"
	}
	v := PageView{Page: page, Title: title, Subtitle: subtitle, Active: active, Breadcrumb: breadcrumb, User: s.cfg.Username, CSRF: csrf(r), Message: alert, MessageType: kind, Data: d, BuildVersion: Version, MultiServer: s.nodes.Enabled(), CanEditMultiServer: !s.cfg.MultiServerExplicit, LocalRoleConfigured: s.cfg.LocalRoleExplicit, SelectedNode: s.selectedNode, CurrentPath: r.URL.RequestURI(), Theme: theme(r), Sections: navigation(s.nodes.Enabled()), SecureCookie: s.auth.secureCookies(r), UnknownProxy: s.auth.unknownProxy(r), SessionCount: s.auth.sessions.count()}
	if s.nodes.Enabled() {
		v.Nodes = s.nodes.All()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "base", v); err != nil {
		slog.Error("render", "page", page, "err", err)
	}
}
func notice(n string) (string, string) {
	switch n {
	case "zone-created":
		return "Zone created successfully.", "ok"
	case "zone-settings":
		return "Zone configuration updated and reloaded.", "ok"
	case "zone-deleted":
		return "API-managed zone deleted.", "ok"
	case "zone-replaced":
		return "Zone contents saved to the authoritative file; serial updated and active zone published.", "ok"
	case "zone-unchanged":
		return "No changes detected in the submitted zone file; nothing was written.", "warn"
	case "record-added":
		return "DNS record created.", "ok"
	case "record-updated":
		return "DNS record updated.", "ok"
	case "record-deleted":
		return "DNS record deleted.", "ok"
	case "notified":
		return "DNS NOTIFY accepted for configured targets. Delivery is not guaranteed.", "ok"
	case "synced":
		return "Secondary synchronization request completed.", "ok"
	case "upstream-added":
		return "Upstream added and configuration reloaded.", "ok"
	case "upstream-updated":
		return "API-managed upstream updated.", "ok"
	case "upstream-deleted":
		return "API-managed upstream removed.", "ok"
	case "policy-updated":
		return "Supported policy settings saved.", "ok"
	case "rule-added":
		return "Block rule added.", "ok"
	case "rule-updated":
		return "Block rule updated.", "ok"
	case "rule-deleted":
		return "Block rule removed.", "ok"
	case "acl-saved":
		return "API-managed ACL saved.", "ok"
	case "acl-deleted":
		return "API-managed ACL deleted.", "ok"
	case "view-saved":
		return "API-managed view saved.", "ok"
	case "view-deleted":
		return "API-managed view deleted.", "ok"
	case "rate-saved":
		return "DNS rate limits saved and reloaded.", "ok"
	case "rate-reset":
		return "DNS rate limits restored from configuration files.", "ok"
	case "cache-flushed":
		return "Cache invalidation completed.", "ok"
	case "reloaded":
		return "Configuration hot reload completed.", "ok"
	case "server-added":
		return "Remote EasyDNS server added. Its availability is checked live.", "ok"
	case "server-removed":
		return "Server connection removed from this panel. The DNS server was not changed.", "ok"
	case "server-role":
		return "Topology label updated. EasyDNS server configuration was not changed.", "ok"
	case "server-selection-expired":
		return "The previously selected server is no longer configured. Select a server before continuing.", "danger"
	case "servers-enabled":
		return "Multi-server management is enabled. Your local EasyDNS remains the default server.", "ok"
	case "servers-disabled":
		return "Multi-server management is disabled. Saved remote connections are retained but inactive.", "ok"
	case "server-inventory-disabled":
		return "Server inventory requires Multi-server management. Enable it in panel settings or in your deployment configuration.", "warn"
	case "zone-restored":
		return "The earlier version is restored.", "ok"
	case "name-allowed":
		return "The name is on the allowlist now. Clients may keep the old answer for a while.", "ok"
	case "blocking-paused":
		return "Blocking is paused.", "ok"
	case "blocking-resumed":
		return "Blocking is on again.", "ok"
	case "dnssec-on":
		return "The zone is signed. Now give the registrar the DS record below.", "ok"
	case "dnssec-saved":
		return "DNSSEC settings saved.", "ok"
	case "dnssec-off":
		return "The zone is not signed any more.", "ok"
	case "ds-seen":
		return "The parent zone has the new DS record. The old key goes by itself after a while.", "ok"
	case "ds-believed":
		return "Noted. The parent zone could not be asked, so your word counts.", "warn"
	case "rule-key-added":
		return "The rule is in force.", "ok"
	case "rule-key-removed":
		return "The rule is removed.", "ok"
	case "key-deleted":
		return "The key is deleted.", "ok"
	case "exception-added":
		return "The signatures of this domain are not checked now.", "ok"
	case "exception-removed":
		return "The domain is checked again.", "ok"
	case "records-saved":
		return "All changes saved.", "ok"
	case "source-updated":
		return "Blocklist source saved.", "ok"
	case "interval-saved":
		return "Saved. Lists with an interval of their own keep it.", "ok"
	case "source-deleted":
		return "Blocklist source deleted.", "ok"
	case "query-log-updated":
		return "Query log settings saved.", "ok"
	case "session-ended":
		return "Signed out.", "ok"
	default:
		return "", ""
	}
}
func redirect(w http.ResponseWriter, r *http.Request, target string) {
	http.Redirect(w, r, target, http.StatusSeeOther)
}
func (s *Server) get(ctx context.Context, path string, out any) error {
	_, err := s.api.Get(ctx, path, out)
	return err
}
func (s *Server) telemetryJSON(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if s.nodes.Enabled() && len(s.nodes.All()) > 1 && (mode == "aggregate" || mode == "split") {
		s.fleetTelemetry(w, r, mode)
		return
	}
	_, _, errText, last := s.telemetry.Status()
	window := telemetry.ParseWindow(r.URL.Query().Get("range"), r.URL.Query().Get("step"), time.Now().UTC())
	smp, err := s.telemetry.Window(window)
	if err != nil {
		errText = "Cannot read persistent metrics: " + err.Error()
		smp = nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"samples": smp, "error": errText, "lastPoll": last, "intervalSeconds": int(telemetry.PollInterval / time.Second), "range": window.Range, "step": window.Step, "stepSeconds": window.StepSeconds, "from": window.From, "to": window.To, "retentionHours": s.retentionDays * 24, "persistent": s.historyDB != nil})
}
func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.parseSession(r); ok {
		redirect(w, r, "/")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = s.templates["login"].ExecuteTemplate(w, "login", map[string]any{"Theme": theme(r), "Error": "", "Username": s.cfg.Username})
}
func (s *Server) loginPost(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Origin denied", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	client := s.auth.clientKey(r)
	pass := r.Form.Get("password")
	u := r.Form.Get("username")
	if !s.auth.reserveLogin(client) {
		w.WriteHeader(http.StatusTooManyRequests)
		_ = s.templates["login"].ExecuteTemplate(w, "login", map[string]any{"Theme": theme(r), "Error": "Too many attempts. Try again later.", "Username": s.cfg.Username})
		return
	}
	if !s.auth.verify(u, pass) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = s.templates["login"].ExecuteTemplate(w, "login", map[string]any{"Theme": theme(r), "Error": "Invalid credentials.", "Username": s.cfg.Username})
		return
	}
	s.auth.clearFailure(client)
	s.auth.setCookie(w, r, s.auth.makeSession(), int(sessionTTL.Seconds()))
	redirect(w, r, "/")
}

// formLimit is the largest request body accepted for a route.
func formLimit(path string) int64 {
	switch {
	case strings.HasPrefix(path, "/zones/") && strings.HasSuffix(path, "/replace"):
		return 24 << 20 // an 8 MiB zone file, URL-encoded
	case path == "/zones":
		return 2 << 20
	case path == "/policies":
		return 1 << 20 // allowlist
	case strings.HasPrefix(path, "/zones/") && strings.HasSuffix(path, "/records/batch"), path == "/records/replace":
		return 512 << 10
	case strings.HasPrefix(path, "/zones/") && strings.Contains(path, "/records"):
		return 16 << 10
	default:
		return 64 << 10
	}
}

// endSession finishes the browser side after the session was revoked. If the
// change could not be written, say so: a restart would bring the session back.
func (s *Server) endSession(w http.ResponseWriter, r *http.Request, err error) {
	s.auth.setCookie(w, r, "", -1)
	clearNodeCookie(w, s.auth.secureCookies(r))
	if err != nil {
		slog.Error("cannot store ended session", "error", err)
		http.Error(w, "Signed out now, but the change could not be written to disk. Restarting the panel could restore the session. Check the panel state directory.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
func getInt(v string, def, min, max int) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < min {
		return def
	}
	if n > max {
		return max
	}
	return n
}
func formValues(r *http.Request, keys ...string) map[string]string {
	m := make(map[string]string, len(keys))
	for _, k := range keys {
		m[k] = r.FormValue(k)
	}
	return m
}
func failAPI(d *PageData, err error) {
	if err != nil {
		d.Error = err.Error()
	}
}
func encQ(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
func callError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
func stringTrim(v string) string { return strings.TrimSpace(v) }
