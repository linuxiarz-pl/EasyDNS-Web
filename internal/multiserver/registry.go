// Package multiserver manages optional connections to independent EasyDNS instances.
// It never creates or changes server-side DNS cluster configuration.
package multiserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/telemetry"
)

const maxRemote = 15

// Role is a user-assigned UI topology label, NOT a DNS configuration setting.
const (
	RolePrimary    = "primary"
	RoleSecondary  = "secondary"
	RoleUnassigned = "unassigned"
)

type Node struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	URL     string `json:"url"`
	Local   bool   `json:"local,omitempty"`
	Managed bool   `json:"managed_by_environment,omitempty"`
}

// StorageID namespaces telemetry and events by both node identity and API
// endpoint. Repointing a saved node does not mix histories from two servers.
func StorageID(n Node) string {
	sum := sha256.Sum256([]byte(n.URL))
	return n.ID + "-" + hex.EncodeToString(sum[:8])
}

type runtime struct {
	node    Node
	api     *easydns.Client
	history *telemetry.History
	cancel  context.CancelFunc
}

type persisted struct {
	LocalRole string `json:"local_role"`
	Remote    []Node `json:"remote"`
}

// panelSettings contains panel-only preferences. It does not affect DNS.
// A setting saved in the web UI overrides the optional environment bootstrap.
type panelSettings struct {
	Enabled bool `json:"multi_server_enabled"`
}

type Registry struct {
	db                *statekv.DB
	retention         time.Duration
	mu                sync.RWMutex
	enabled           bool
	store             string
	settings          string
	tokenDir          string
	local             *runtime
	remote            []*runtime
	managed           []*runtime // Environment-provided tokens are kept in memory only.
	allowInsecureHTTP bool
	envLocalRole      string
	started           bool
	runCtx            context.Context
}

func ValidateURL(value string) (string, error) { return ValidateURLWithHTTP(value, false) }

// Insecure HTTP requires an explicit operator opt-in (isolated Docker/LAN only).
func ValidateURLWithHTTP(value string, allowInsecure bool) (string, error) {
	raw := strings.TrimSpace(value)
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.Opaque != "" {
		return "", errors.New("enter a base URL without path, query, credentials, or fragment")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("only HTTPS and loopback HTTP are supported")
	}
	if u.Scheme == "http" {
		host := strings.Trim(u.Hostname(), "[]")
		ip := net.ParseIP(host)
		if !allowInsecure && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("remote node URLs require HTTPS with a trusted certificate; HTTP is allowed only on loopback")
		}
	}
	if u.Port() != "" {
		if len(u.Port()) > 5 {
			return "", errors.New("invalid port")
		}
	}
	return strings.TrimSuffix(raw, "/"), nil
}
func validateRole(role string) bool {
	return role == RolePrimary || role == RoleSecondary || role == RoleUnassigned
}
func ValidateName(name string) error {
	if len(name) < 2 || len(name) > 64 || strings.TrimSpace(name) != name || strings.ContainsAny(name, "\r\n\x00") {
		return errors.New("node name must be 2–64 characters without leading/trailing whitespace")
	}
	return nil
}
func ValidateToken(t string) error {
	if len(t) == 0 || len(t) > 4096 || strings.ContainsAny(t, "\x00\r\n") || strings.TrimSpace(t) != t {
		return errors.New("provide a valid EasyDNS control token (up to 4096 characters, no whitespace at the ends)")
	}
	return nil
}
func New(enabled bool, stateDir string, localURL, localTokenFile, localSocket string) (*Registry, error) {
	return NewWithToken(enabled, stateDir, localURL, localTokenFile, localSocket, "")
}

func NewWithToken(enabled bool, stateDir string, localURL, localTokenFile, localSocket, localToken string) (*Registry, error) {
	return NewConfigured(enabled, false, false, stateDir, localURL, localTokenFile, localSocket, localToken)
}

// NewConfigured optionally makes the explicit environment flag authoritative.
func NewConfigured(enabled, environmentOverride, allowInsecureHTTP bool, stateDir, localURL, localTokenFile, localSocket, localToken string) (*Registry, error) {
	client, err := easydns.NewWithToken(localURL, localTokenFile, localSocket, localToken)
	if err != nil {
		return nil, err
	}
	local := &runtime{node: Node{ID: "local", Name: "Local EasyDNS", Role: RolePrimary, URL: localURL, Local: true}, api: client, history: telemetry.New()}
	reg := &Registry{enabled: enabled, store: filepath.Join(stateDir, "nodes.json"), settings: filepath.Join(stateDir, "settings.json"), tokenDir: filepath.Join(stateDir, "tokens"), local: local, allowInsecureHTTP: allowInsecureHTTP, envLocalRole: RolePrimary}
	// A mode explicitly configured in TOML or environment takes precedence over
	// old UI preferences, including a stale or damaged settings.json. UI
	// preferences are consulted only when neither configuration source sets it.
	if !environmentOverride {
		settingsRaw, err := os.ReadFile(reg.settings)
		if err == nil {
			var pref panelSettings
			if err := json.Unmarshal(settingsRaw, &pref); err != nil {
				return nil, fmt.Errorf("decode panel preferences: %w", err)
			}
			reg.enabled = pref.Enabled
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read panel preferences: %w", err)
		}
	}
	// Leave the default single-server panel independent of optional fleet data.
	// An invalid saved node list must not block an explicitly disabled feature.
	if reg.enabled {
		localRole, remote, err := reg.loadNodes()
		if err != nil {
			return nil, err
		}
		reg.local.node.Role = localRole
		reg.remote = remote
	}
	return reg, nil
}

// loadNodes validates stored metadata without mutating the active registry.
// Caller holds the write lock when loading at runtime.
func (r *Registry) loadNodes() (string, []*runtime, error) {
	localRole := RolePrimary
	raw, err := os.ReadFile(r.store)
	if errors.Is(err, os.ErrNotExist) {
		return localRole, nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("read server registry: %w", err)
	}
	var saved persisted
	if err := json.Unmarshal(raw, &saved); err != nil {
		return "", nil, fmt.Errorf("decode server registry: %w", err)
	}
	if saved.LocalRole != "" {
		if !validateRole(saved.LocalRole) {
			return "", nil, errors.New("invalid local node role in registry")
		}
		localRole = saved.LocalRole
	}
	if len(saved.Remote) > maxRemote {
		return "", nil, errors.New("node registry exceeds maximum servers")
	}
	primaryCount := 0
	if localRole == RolePrimary {
		primaryCount++
	}
	ids := map[string]bool{"local": true}
	names := map[string]bool{strings.ToLower(r.local.node.Name): true}
	remote := make([]*runtime, 0, len(saved.Remote))
	for _, n := range saved.Remote {
		// Migrate old builds: environment-managed entries are rebuilt from .env.
		if n.Managed {
			continue
		}
		if ids[n.ID] || !validNodeID(n.ID) || !validateRole(n.Role) || ValidateName(n.Name) != nil || names[strings.ToLower(n.Name)] {
			return "", nil, errors.New("invalid or duplicate node entry in registry")
		}
		ids[n.ID] = true
		names[strings.ToLower(n.Name)] = true
		if n.Role == RolePrimary {
			primaryCount++
		}
		u, e := ValidateURLWithHTTP(n.URL, r.allowInsecureHTTP)
		if e != nil {
			return "", nil, fmt.Errorf("invalid configured URL for %s: %w", n.ID, e)
		}
		n.URL = u
		n.Local = false
		api, e := easydns.New(n.URL, filepath.Join(r.tokenDir, n.ID+".token"), "")
		if e != nil {
			return "", nil, e
		}
		remote = append(remote, &runtime{node: n, api: api, history: telemetry.New()})
	}
	if primaryCount > 1 {
		return "", nil, errors.New("only one node may have the Primary topology label")
	}
	return localRole, remote, nil
}
func validNodeID(s string) bool {
	if len(s) != 24 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}

// ApplyEnvironment configures the optional remote nodes declared in .env.
// Slots are stable identifiers across restarts: editing a URL or token updates
// the existing node instead of adding another. UI-managed nodes are preserved;
// removing an environment slot removes only its environment-managed node.
// No EasyDNS configuration is modified.
func (r *Registry) ApplyEnvironment(localName, localRole string, seeds []config.ServerSeed) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return errors.New("environment configuration can be applied only at startup")
	}
	if err := ValidateName(localName); err != nil {
		return fmt.Errorf("local server name: %w", err)
	}
	if !validateRole(localRole) {
		return errors.New("invalid local server topology label")
	}
	// Load saved nodes even while single-server mode is disabled only when
	// environment-managed slots exist. A broken optional fleet file must not
	// prevent the default local-only service from starting.
	r.local.node.Name = localName
	r.local.node.Role = localRole
	r.envLocalRole = localRole
	if len(seeds) == 0 && !r.enabled {
		return nil
	}
	savedRole, existing, err := r.loadNodes()
	if err != nil {
		return err
	}
	_ = savedRole
	existingByID := make(map[string]*runtime, len(existing))
	for _, n := range existing {
		existingByID[n.node.ID] = n
	}
	next := make([]*runtime, 0, len(existing)+len(seeds))
	for _, n := range existing {
		if !n.node.Managed {
			next = append(next, n)
		}
	}
	// Validate all remote entries before writing tokens or changing registry.
	type candidate struct {
		node  Node
		token string
	}
	var configured []candidate
	seen := map[string]bool{strings.ToLower(localName): true}
	primaryCount := 0
	if localRole == RolePrimary {
		primaryCount++
	}
	for _, n := range next {
		if seen[strings.ToLower(n.node.Name)] {
			return errors.New("duplicate name between local and saved remote server")
		}
		seen[strings.ToLower(n.node.Name)] = true
		if n.node.Role == RolePrimary {
			primaryCount++
		}
	}
	for _, seed := range seeds {
		if seed.Slot < 1 || seed.Slot > maxRemote {
			return errors.New("environment server slot out of range")
		}
		if err := ValidateName(seed.Name); err != nil {
			return fmt.Errorf("server slot %d name: %w", seed.Slot, err)
		}
		if !validateRole(seed.Role) {
			return fmt.Errorf("server slot %d: invalid topology label", seed.Slot)
		}
		u, err := ValidateURLWithHTTP(seed.URL, r.allowInsecureHTTP)
		if err != nil {
			return fmt.Errorf("server slot %d URL: %w", seed.Slot, err)
		}
		secret := seed.Token
		if seed.TokenFile != "" {
			bytes, e := os.ReadFile(seed.TokenFile)
			if e != nil {
				return fmt.Errorf("server slot %d: cannot read token file: %w", seed.Slot, e)
			}
			secret = strings.TrimSpace(string(bytes))
		}
		if err := ValidateToken(secret); err != nil {
			return fmt.Errorf("server slot %d token: %w", seed.Slot, err)
		}
		if seen[strings.ToLower(seed.Name)] {
			return fmt.Errorf("server slot %d: duplicate node name", seed.Slot)
		}
		seen[strings.ToLower(seed.Name)] = true
		if seed.Role == RolePrimary {
			primaryCount++
		}
		hash := sha256.Sum256([]byte(fmt.Sprintf("EasyDNS-Web/env-slot/%d", seed.Slot)))
		id := hex.EncodeToString(hash[:12])
		if old, ok := existingByID[id]; ok && !old.node.Managed {
			return fmt.Errorf("server slot %d: reserved ID collision", seed.Slot)
		}
		configured = append(configured, candidate{node: Node{ID: id, Name: seed.Name, Role: seed.Role, URL: u, Managed: true}, token: secret})
	}
	if primaryCount > 1 {
		return errors.New("only one server may have the Primary topology label")
	}
	if len(next)+len(configured) > maxRemote {
		return errors.New("too many remote servers (maximum 15)")
	}
	var managed []*runtime
	for _, c := range configured {
		// .env secrets are used directly; do not copy them to the state volume.
		api, err := easydns.NewWithToken(c.node.URL, "", "", c.token)
		if err != nil {
			return err
		}
		old := existingByID[c.node.ID]
		history := telemetry.New()
		if old != nil && old.node.URL == c.node.URL {
			history = old.history
		}
		node := &runtime{node: c.node, api: api, history: history}
		next = append(next, node)
		managed = append(managed, node)
	}
	if err := r.saveLocked(localRole, next); err != nil {
		return fmt.Errorf("save server registry: %w", err)
	}
	// Remove files left by older releases; configured env tokens now remain
	// in memory, even when a new token is set for the same numbered slot.
	for _, c := range configured {
		_ = os.Remove(filepath.Join(r.tokenDir, c.node.ID+".token"))
	}
	for _, n := range existing {
		if !n.node.Managed {
			continue
		}
		stillConfigured := false
		for _, c := range configured {
			if c.node.ID == n.node.ID {
				stillConfigured = true
				break
			}
		}
		if !stillConfigured {
			_ = os.Remove(filepath.Join(r.tokenDir, n.node.ID+".token"))
		}
	}
	r.local.node.Name = localName
	r.local.node.Role = localRole
	r.managed = managed
	if r.enabled {
		r.remote = next
	}
	return nil
}

// AttachStore binds each existing node's sampled series to the panel-local
// binary database. IDs are stable across restarts and distinguish servers.
func (r *Registry) AttachStore(db *statekv.DB, retention time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.local.history.Attach(db, StorageID(r.local.node), retention); err != nil {
		return err
	}
	for _, n := range r.remote {
		if err := n.history.Attach(db, StorageID(n.node), retention); err != nil {
			return err
		}
	}
	r.db, r.retention = db, retention
	return nil
}

func (r *Registry) Enabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

// SetEnabled switches the optional fleet UI on or off immediately. Remote
// definitions and per-server bearer tokens are retained when disabled.
func (r *Registry) SetEnabled(enabled bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var remote []*runtime
	if enabled && !r.enabled {
		var err error
		_, remote, err = r.loadNodes()
		if err != nil {
			return err
		}
		if r.db != nil {
			for _, n := range remote {
				if err := n.history.Attach(r.db, StorageID(n.node), r.retention); err != nil {
					return err
				}
			}
			for _, n := range r.managed {
				if err := n.history.Attach(r.db, StorageID(n.node), r.retention); err != nil {
					return err
				}
			}
		}
	}
	data, err := json.MarshalIndent(panelSettings{Enabled: enabled}, "", "  ")
	if err != nil {
		return err
	}
	if err = writePrivateFile(r.settings, append(data, '\n')); err != nil {
		return fmt.Errorf("save multi-server preference: %w", err)
	}
	if r.enabled == enabled {
		return nil
	}
	r.enabled = enabled
	if enabled {
		r.local.node.Role = r.envLocalRole
		r.remote = append(remote, r.managed...)
	}
	for _, n := range r.remote {
		if enabled {
			r.startNodeLocked(n)
		} else if n.cancel != nil {
			n.cancel()
			n.cancel = nil
		}
	}
	return nil
}
func (r *Registry) All() []Node {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := []Node{r.local.node}
	for _, n := range r.remote {
		res = append(res, n.node)
	}
	return res
}
func (r *Registry) client(id string) *runtime {
	if id == "local" || id == "" {
		return r.local
	}
	for _, v := range r.remote {
		if v.node.ID == id {
			return v
		}
	}
	return nil
}
func (r *Registry) Get(id string) (Node, *easydns.Client, *telemetry.History, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := r.client(id)
	if n == nil {
		return Node{}, nil, nil, false
	}
	return n.node, n.api, n.history, true
}
func (r *Registry) Default() (Node, *easydns.Client, *telemetry.History) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.local.node, r.local.api, r.local.history
}
func (r *Registry) saveLocked(localRole string, remote []*runtime) error {
	saved := persisted{LocalRole: localRole}
	for _, n := range remote {
		if n.node.Managed {
			continue
		}
		saved.Remote = append(saved.Remote, n.node)
	}
	data, e := json.MarshalIndent(saved, "", "  ")
	if e != nil {
		return e
	}
	return writePrivateFile(r.store, append(data, '\n'))
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".nodes-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0600); e != nil {
		f.Close()
		return e
	}
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(name, path)
}
func (r *Registry) Add(name, role, baseURL, secret string) (Node, error) {
	if !r.Enabled() {
		return Node{}, errors.New("multi-server mode is disabled")
	}
	if err := ValidateName(name); err != nil {
		return Node{}, err
	}
	if !validateRole(role) {
		return Node{}, errors.New("invalid topology label")
	}
	baseURL, err := ValidateURLWithHTTP(baseURL, r.allowInsecureHTTP)
	if err != nil {
		return Node{}, err
	}
	if err = ValidateToken(secret); err != nil {
		return Node{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return Node{}, errors.New("multi-server mode is disabled")
	}
	if len(r.remote) >= maxRemote {
		return Node{}, errors.New("maximum remote server count reached")
	}
	if role == RolePrimary && r.hasPrimaryLocked("") {
		return Node{}, errors.New("a Primary node already exists; change its label before adding another")
	}
	if strings.EqualFold(r.local.node.Name, name) {
		return Node{}, errors.New("node name already exists")
	}
	for _, v := range r.remote {
		if strings.EqualFold(v.node.Name, name) {
			return Node{}, errors.New("node name already exists")
		}
	}
	raw := make([]byte, 12)
	if _, err = rand.Read(raw); err != nil {
		return Node{}, err
	}
	n := Node{ID: hex.EncodeToString(raw), Name: name, Role: role, URL: baseURL}
	api, err := easydns.New(n.URL, filepath.Join(r.tokenDir, n.ID+".token"), "")
	if err != nil {
		return Node{}, err
	}
	if err = os.MkdirAll(r.tokenDir, 0700); err != nil {
		return Node{}, err
	}
	secretPath := filepath.Join(r.tokenDir, n.ID+".token")
	// A secret is written only by the panel service account, never to HTML or logs.
	f, err := os.OpenFile(secretPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Node{}, err
	}
	if _, err = f.WriteString(secret + "\n"); err != nil {
		f.Close()
		os.Remove(secretPath)
		return Node{}, err
	}
	if err = f.Close(); err != nil {
		os.Remove(secretPath)
		return Node{}, err
	}
	nr := &runtime{node: n, api: api, history: telemetry.New()}
	if r.db != nil {
		if err := nr.history.Attach(r.db, StorageID(n), r.retention); err != nil {
			os.Remove(secretPath)
			return Node{}, err
		}
	}
	newer := append(append([]*runtime{}, r.remote...), nr)
	if err = r.saveLocked(r.local.node.Role, newer); err != nil {
		os.Remove(secretPath)
		return Node{}, err
	}
	r.remote = newer
	if r.started {
		r.startNodeLocked(nr)
	}
	return n, nil
}
func (r *Registry) hasPrimaryLocked(except string) bool {
	if r.local.node.ID != except && r.local.node.Role == RolePrimary {
		return true
	}
	for _, v := range r.remote {
		if v.node.ID != except && v.node.Role == RolePrimary {
			return true
		}
	}
	return false
}
func (r *Registry) SetRole(id, role string) error {
	if !validateRole(role) {
		return errors.New("invalid topology label")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return errors.New("multi-server mode is disabled")
	}
	n := r.client(id)
	if n == nil {
		return errors.New("server not found")
	}
	if n.node.Managed {
		return errors.New("this server is managed by environment variables; change .env and restart the panel")
	}
	if role == RolePrimary && r.hasPrimaryLocked(id) {
		return errors.New("a Primary node already exists; change that node to Unassigned first")
	}
	old := n.node.Role
	n.node.Role = role
	if err := r.saveLocked(r.local.node.Role, r.remote); err != nil {
		n.node.Role = old
		return err
	}
	return nil
}
func (r *Registry) Remove(id string) error {
	if id == "local" {
		return errors.New("the local EasyDNS server cannot be removed")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return errors.New("multi-server mode is disabled")
	}
	newer := make([]*runtime, 0, len(r.remote))
	var removed *runtime
	for _, n := range r.remote {
		if n.node.ID == id {
			removed = n
		} else {
			newer = append(newer, n)
		}
	}
	if removed == nil {
		return errors.New("server not found")
	}
	if removed.node.Managed {
		return errors.New("this server is managed by environment variables; change .env and restart the panel")
	}
	if err := r.saveLocked(r.local.node.Role, newer); err != nil {
		return err
	}
	r.remote = newer
	if removed.cancel != nil {
		removed.cancel()
	}
	// Remove the secret only after the registry no longer references it.
	if err := os.Remove(filepath.Join(r.tokenDir, id+".token")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("node removed but token file cleanup failed: %w", err)
	}
	return nil
}
func (r *Registry) startNodeLocked(n *runtime) {
	if !r.started || r.runCtx == nil {
		return
	}
	ctx, cancel := context.WithCancel(r.runCtx)
	n.cancel = cancel
	go n.history.Run(ctx, n.api)
}
func (r *Registry) Run(ctx context.Context) {
	r.mu.Lock()
	r.started = true
	r.runCtx = ctx
	r.startNodeLocked(r.local)
	if r.enabled {
		for _, n := range r.remote {
			r.startNodeLocked(n)
		}
	}
	r.mu.Unlock()
	<-ctx.Done()
	r.mu.Lock()
	r.started = false
	r.runCtx = nil
	r.mu.Unlock()
}

type Probe struct {
	Node      Node
	Health    easydns.Health
	Status    easydns.Status
	State     string // healthy, degraded, offline
	Error     string
	CheckedAt time.Time
}

func (r *Registry) ProbeAll(ctx context.Context) []Probe {
	ids := r.All()
	result := make([]Probe, len(ids))
	var wg sync.WaitGroup
	for i, node := range ids {
		wg.Add(1)
		go func(i int, n Node) {
			defer wg.Done()
			p := Probe{Node: n, State: "offline", CheckedAt: time.Now()}
			_, api, _, ok := r.Get(n.ID)
			if !ok {
				p.Error = "Server removed"
				result[i] = p
				return
			}
			localCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, hErr := api.Get(localCtx, "/api/v1/health", &p.Health)
			_, sErr := api.Get(localCtx, "/api/v1/status", &p.Status)
			if hErr != nil || sErr != nil {
				if sErr != nil {
					p.Error = sErr.Error()
				} else {
					p.Error = hErr.Error()
				}
			} else if strings.EqualFold(p.Health.Status, "ok") {
				p.State = "healthy"
			} else {
				p.State = "degraded"
			}
			result[i] = p
		}(i, node)
	}
	wg.Wait()
	return result
}

type Comparison struct {
	Node           Node
	Zone           easydns.Zone
	Present        bool
	Error          string
	Serial         string
	MatchesPrimary bool
}

func ValidateZone(zone string) error {
	if len(zone) < 1 || len(zone) > 253 || strings.Trim(zone, ". ") == "" {
		return errors.New("enter a valid zone name")
	}
	for _, ch := range zone {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '-' || ch == '_') {
			return errors.New("invalid characters in zone name")
		}
	}
	return nil
}
func (r *Registry) Compare(ctx context.Context, zone string) ([]Comparison, error) {
	if err := ValidateZone(zone); err != nil {
		return nil, err
	}
	ns := r.All()
	result := make([]Comparison, len(ns))
	var wg sync.WaitGroup
	for i, n := range ns {
		wg.Add(1)
		go func(i int, n Node) {
			defer wg.Done()
			v := Comparison{Node: n, Serial: "none"}
			_, api, _, ok := r.Get(n.ID)
			if !ok {
				v.Error = "Server removed"
				result[i] = v
				return
			}
			localCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
			defer cancel()
			_, err := api.Get(localCtx, "/api/v1/zones/"+easydns.Escape(zone), &v.Zone)
			if err != nil {
				var ae *easydns.Error
				if errors.As(err, &ae) && ae.Status == 404 {
					v.Error = "Zone not found"
				} else {
					v.Error = err.Error()
				}
			} else {
				v.Present = true
				v.Serial = v.Zone.SerialText()
			}
			result[i] = v
		}(i, n)
	}
	wg.Wait()
	primarySerial := ""
	for _, c := range result {
		if c.Node.Role == RolePrimary && c.Present && c.Zone.Serial != nil {
			primarySerial = c.Serial
			break
		}
	}
	if primarySerial != "" {
		for i := range result {
			result[i].MatchesPrimary = result[i].Present && result[i].Serial == primarySerial
		}
	}
	return result, nil
}
