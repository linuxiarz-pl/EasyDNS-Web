package easydns

import (
	"fmt"
	"strings"
	"time"
)

type Pagination struct {
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Total   int `json:"total"`
}
type Page[T any] struct {
	Items      []T        `json:"items"`
	Pagination Pagination `json:"pagination"`
	Serial     uint32     `json:"serial"`
}
type Health struct {
	Status       string   `json:"status"`
	ExpiredZones []string `json:"expired_zones"`
}
type Roles struct {
	Primary           int    `json:"primary"`
	Secondary         int    `json:"secondary"`
	Recursive         bool   `json:"recursive"`
	Forwarder         bool   `json:"forwarder"`
	ForwardZones      int    `json:"forward_zones"`
	DefaultResolution string `json:"default_resolution"`
}
type Status struct {
	Version          string         `json:"version"`
	Mode             string         `json:"mode"`
	UptimeSeconds    uint64         `json:"uptime_seconds"`
	Roles            Roles          `json:"roles"`
	Listeners        map[string]any `json:"listeners"`
	Zones            []Zone         `json:"zones"`
	DNSSECValidation any            `json:"dnssec_validation"`
	Blocking         *Blocking      `json:"blocking"`
}
type Cache struct {
	Entries     uint64 `json:"entries"`
	Capacity    uint64 `json:"capacity"`
	Hits        uint64 `json:"hits"`
	Misses      uint64 `json:"misses"`
	Inserts     uint64 `json:"inserts"`
	Evictions   uint64 `json:"evictions"`
	Expired     uint64 `json:"expired"`
	StaleServed uint64 `json:"stale_served"`
	Prefetches  uint64 `json:"prefetches"`
}
type Stats struct {
	QueriesTotal  uint64            `json:"queries_total"`
	Responses     map[string]uint64 `json:"responses"`
	Sources       map[string]uint64 `json:"sources"`
	LatencyP50S   float64           `json:"latency_p50_s"`
	LatencyP95S   float64           `json:"latency_p95_s"`
	LatencyP99S   float64           `json:"latency_p99_s"`
	Cache         Cache             `json:"cache"`
	CacheHitRate  float64           `json:"cache_hit_rate"`
	Blocked       uint64            `json:"blocked"`
	RateLimited   uint64            `json:"rate_limited"`
	UptimeSeconds uint64            `json:"uptime_seconds"`
	// Reported since EasyDNS 0.1.11; older servers leave them empty.
	Types             map[string]uint64 `json:"types"`
	Transports        map[string]uint64 `json:"transports"`
	AnswerCache       AnswerCache       `json:"answer_cache"`
	ResponseRateLimit ResponseRateLimit `json:"response_rate_limit"`
	DNSSEC            DNSSECResults     `json:"dnssec"`
	Upstream          UpstreamTotals    `json:"upstream"`
	Transfers         TransferTotals    `json:"transfers"`
	Notify            NotifyTotals      `json:"notify"`
	Updates           UpdateTotals      `json:"updates"`
	TSIGFailures      uint64            `json:"tsig_failures"`
	Malformed         uint64            `json:"malformed"`
	TCPConnections    uint64            `json:"tcp_connections"`
	// Reported since EasyDNS 0.1.14.
	Cookies           *CookieTotals `json:"cookies"`
	QueriesInProgress uint64        `json:"queries_in_progress"`
	MemoryBytes       uint64        `json:"memory_bytes"`
}

// Detailed tells whether the server reports the 0.1.11 statistics.
func (s Stats) Detailed() bool { return s.Transports != nil }

// CookieTotals counts queries with a DNS Cookie. Valid means the client showed a cookie
// this server gave it, so its address is not forged.
type CookieTotals struct {
	Enabled    bool   `json:"enabled"`
	Valid      uint64 `json:"valid"`
	Unverified uint64 `json:"unverified"`
	Malformed  uint64 `json:"malformed"`
}

// AnswerCache keeps complete encoded answers, in front of the record cache.
type AnswerCache struct {
	Enabled bool   `json:"enabled"`
	Entries uint64 `json:"entries"`
	Hits    uint64 `json:"hits"`
	Misses  uint64 `json:"misses"`
}
type ResponseRateLimit struct {
	Enabled   bool   `json:"enabled"`
	Dropped   uint64 `json:"dropped"`
	Truncated uint64 `json:"truncated"`
}
type DNSSECResults struct {
	Secure   uint64 `json:"secure"`
	Insecure uint64 `json:"insecure"`
	Bogus    uint64 `json:"bogus"`
}
type UpstreamTotals struct {
	Errors             uint64  `json:"errors"`
	LatencyP50S        float64 `json:"latency_p50_s"`
	LatencyP95S        float64 `json:"latency_p95_s"`
	RecursionQueries   uint64  `json:"recursion_queries"`
	SynthesisedAnswers uint64  `json:"synthesised_answers"`
}
type TransferTotals struct {
	Served  uint64 `json:"served"`
	Refused uint64 `json:"refused"`
}
type NotifyTotals struct {
	Received uint64 `json:"received"`
	Refused  uint64 `json:"refused"`
}
type UpdateTotals struct {
	Applied uint64 `json:"applied"`
	Refused uint64 `json:"refused"`
}

// ZoneChange is one step in the zone journal.
type ZoneChange struct {
	FromSerial    uint32   `json:"from_serial"`
	Serial        uint32   `json:"serial"`
	TimeUnix      *int64   `json:"time_unix"`
	Removed       []Record `json:"removed"`
	RemovedTotal  int      `json:"removed_total"`
	Added         []Record `json:"added"`
	AddedTotal    int      `json:"added_total"`
	DNSSECRecords int      `json:"dnssec_records"`
	// Only the addresses of ANAME targets changed (EasyDNS 0.1.14).
	AliasRefresh bool `json:"alias_refresh"`
}
type ZoneHistory struct {
	Items  []ZoneChange `json:"items"`
	Total  int          `json:"total"`
	Kept   int          `json:"kept"`
	Serial *uint32      `json:"serial"`
}
type ZoneState struct {
	Serial          *uint32 `json:"serial"`
	Loaded          bool    `json:"loaded"`
	Expired         bool    `json:"expired"`
	Records         int     `json:"records"`
	Source          *string `json:"source"`
	LastRefreshUnix *int64  `json:"last_refresh_unix"`
	LastSuccessUnix *int64  `json:"last_success_unix"`
	NextRefreshUnix *int64  `json:"next_refresh_unix"`
	ExpiresAtUnix   *int64  `json:"expires_at_unix"`
	LastError       *string `json:"last_error"`
	NotifiesSent    uint64  `json:"notifies_sent"`
	NotifiesFailed  uint64  `json:"notifies_failed"`
}
type Zone struct {
	Name           string         `json:"name"`
	Kind           string         `json:"kind"`
	Views          []string       `json:"views"`
	Serial         *uint32        `json:"serial"`
	Loaded         bool           `json:"loaded"`
	Expired        bool           `json:"expired"`
	Records        int            `json:"records"`
	Status         ZoneState      `json:"status"`
	Config         ZoneConfig     `json:"config"`
	JournalEntries int            `json:"journal_entries"`
	DNSSEC         map[string]any `json:"dnssec"`
	APIManaged     bool           `json:"api_managed"`
	SettingsETag   string         `json:"settings_etag"`
	// Reported since EasyDNS 0.1.11.
	Queries *uint64 `json:"queries"`
	Signed  *bool   `json:"signed"`
	// Reported since EasyDNS 0.1.14, also when the zone has no ANAME record.
	Aliases []Alias `json:"aliases"`
}

// Alias is an ANAME record with the addresses its target has now.
type Alias struct {
	Name        string   `json:"name"`
	Target      string   `json:"target"`
	TTL         uint32   `json:"ttl"`
	Addresses   []string `json:"addresses"`
	CheckedUnix *int64   `json:"checked_unix"`
	ChangedUnix *int64   `json:"changed_unix"`
	NextUnix    *int64   `json:"next_unix"`
	Error       *string  `json:"error"`
}

// Since0114 tells whether the server knows ANAME records and transfers over TLS.
func (z Zone) Since0114() bool { return z.Aliases != nil }

// Alias finds the state of the ANAME record of a name.
func (z Zone) Alias(name, rtype string) *Alias {
	if rtype != "ANAME" {
		return nil
	}
	for i := range z.Aliases {
		if strings.EqualFold(z.Aliases[i].Name, name) {
			return &z.Aliases[i]
		}
	}
	return nil
}

// Secondary transfer client settings. The TSIG key here signs outbound
// SOA/IXFR/AXFR requests; transfer_tsig_key on ZoneConfig authorizes inbound transfers.
type TransferClientConfig struct {
	Prefer       string  `json:"prefer"`
	FallbackAXFR bool    `json:"fallback_axfr"`
	TSIGKey      *string `json:"tsig_key"`
	Timeout      string  `json:"timeout"`
	MaxRecords   uint64  `json:"max_records"`
	// Transfers over TLS (RFC 9103), since EasyDNS 0.1.14.
	TLS *TransferTLS `json:"tls"`
}

// TransferTLS is how a secondary checks the certificate of its primaries.
type TransferTLS struct {
	Name      string   `json:"name"`
	CAFile    string   `json:"ca_file,omitempty"`
	PinSHA256 []string `json:"pin_sha256,omitempty"`
}

type ConfigIssue struct {
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Message  string `json:"message"`
}
type ConfigPreflight struct {
	Valid    bool          `json:"valid"`
	Errors   int           `json:"errors"`
	Warnings int           `json:"warnings"`
	Issues   []ConfigIssue `json:"issues"`
}

type ZoneConfig struct {
	Name            string               `json:"name"`
	Type            string               `json:"type"`
	Notify          []string             `json:"notify"`
	TransferACL     []string             `json:"transfer_acl"`
	Primaries       []string             `json:"primaries"`
	File            *string              `json:"file"`
	DNSSEC          map[string]any       `json:"dnssec"`
	Transfer        TransferClientConfig `json:"transfer"`
	JournalSize     uint64               `json:"journal_size"`
	UpdateKeys      []string             `json:"update_keys"`
	UpdateACL       []string             `json:"update_acl"`
	Views           []string             `json:"views"`
	AllowNotify     []string             `json:"allow_notify"`
	TransferTSIGKey *string              `json:"transfer_tsig_key"`
	NotifyTSIGKey   *string              `json:"notify_tsig_key"`
	// The zone is given away only over TLS or QUIC.
	TransferRequireTLS bool `json:"transfer_require_tls"`
}

func (z Zone) IsPrimary() bool   { return strings.EqualFold(z.Kind, "primary") }
func (z Zone) IsSecondary() bool { return strings.EqualFold(z.Kind, "secondary") }
func (z Zone) StateText() string {
	if z.Expired {
		return "Expired"
	}
	if !z.Loaded {
		return "Not loaded"
	}
	return "Loaded"
}
func (z Zone) SerialText() string {
	if z.Serial == nil {
		return "none"
	}
	return fmt.Sprint(*z.Serial)
}
func (z Zone) SyncText() string {
	if z.IsPrimary() {
		return "Not applicable"
	}
	if z.Expired {
		return "Expired"
	}
	if z.Status.LastError != nil && *z.Status.LastError != "" {
		return "Error"
	}
	if z.Status.LastSuccessUnix != nil {
		return "Last sync OK"
	}
	return "Not yet synced"
}
func (z Zone) QueriesText() string {
	if z.Queries == nil {
		return "not reported"
	}
	return fmt.Sprint(*z.Queries)
}

// DNSSECGenerated tells whether the server makes records of this type itself.
func (z Zone) DNSSECGenerated(rtype string) bool {
	if len(z.DNSSEC) == 0 {
		return false
	}
	switch strings.ToUpper(rtype) {
	case "RRSIG", "NSEC", "NSEC3", "NSEC3PARAM", "DNSKEY", "CDS", "CDNSKEY":
		return true
	}
	return false
}
func (z Zone) LastSync() string {
	if z.Status.LastSuccessUnix == nil {
		return "never"
	}
	return time.Unix(*z.Status.LastSuccessUnix, 0).Local().Format("2006-01-02 15:04:05")
}

type Record struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	TTL  uint32 `json:"ttl"`
	Data string `json:"data"`
}
type Transfer struct {
	TimeUnix   int64   `json:"time_unix"`
	Direction  string  `json:"direction"`
	Kind       string  `json:"kind"`
	Peer       string  `json:"peer"`
	Serial     *uint32 `json:"serial"`
	Records    int     `json:"records"`
	OK         bool    `json:"ok"`
	Error      *string `json:"error"`
	DurationMS uint64  `json:"duration_ms"`
}
type UpstreamGroup struct {
	Group    string     `json:"group"`
	Strategy string     `json:"strategy"`
	Servers  []Upstream `json:"servers"`
}
type Upstream struct {
	ID       string        `json:"id"`
	Address  string        `json:"address"`
	Editable bool          `json:"editable"`
	Stats    UpstreamStats `json:"stats"`
}
type UpstreamStats struct {
	Queries             uint64   `json:"queries"`
	Failures            uint64   `json:"failures"`
	ConsecutiveFailures uint32   `json:"consecutive_failures"`
	EWMARTTMS           *float64 `json:"ewma_rtt_ms"`
	CircuitOpenForMS    *uint64  `json:"circuit_open_for_ms"`
	LastError           *string  `json:"last_error"`
	Healthy             bool     `json:"healthy"`
}
type QueryResult struct {
	RCode     string   `json:"rcode"`
	AA        bool     `json:"aa"`
	Answers   []Record `json:"answers"`
	Authority []Record `json:"authority"`
	ElapsedMS float64  `json:"elapsed_ms"`
	// Why the server answered this way (RFC 8914), since EasyDNS 0.1.14.
	EDE *ExtendedError `json:"ede"`
}
type ExtendedError struct {
	Code int    `json:"code"`
	Name string `json:"name"`
	Text string `json:"text"`
}
type AuditItem struct {
	TimeUnix int64  `json:"time_unix"`
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Result   string `json:"result"`
	Detail   string `json:"detail"`
}
type Blocklists struct {
	Lists          []map[string]any          `json:"lists"`
	Loaded         []string                  `json:"loaded"`
	Rules          int                       `json:"rules"`
	UpdateInterval string                    `json:"update_interval"`
	State          map[string]map[string]any `json:"state"`
}

// Decision is what filtering does with one name for one client.
type Decision struct {
	Name              string         `json:"name"`
	Type              string         `json:"type"`
	Client            string         `json:"client"`
	Decision          string         `json:"decision"`
	ProtectionEnabled bool           `json:"protection_enabled"`
	PausedUntil       *int64         `json:"paused_until"`
	ClientPolicy      map[string]any `json:"client_policy"`
	Match             *struct {
		List     string `json:"list"`
		Rule     string `json:"rule"`
		Category string `json:"category"`
		Action   string `json:"action"`
	} `json:"match"`
}
type Policies struct {
	APIManagedACLs          []string         `json:"api_managed_acls"`
	APIManagedViews         []string         `json:"api_managed_views"`
	RateLimitOverridden     bool             `json:"rate_limit_overridden"`
	RecursionAllowedClients []string         `json:"recursion_allowed_clients"`
	ACLs                    map[string]any   `json:"acls"`
	Views                   []map[string]any `json:"views"`
	RateLimit               map[string]any   `json:"rate_limit"`
	Policy                  map[string]any   `json:"policy"`
	APIAllowedClients       []string         `json:"api_allowed_clients"`
	Blocking                *Blocking        `json:"blocking"`
}

// BlockRule is always an API-owned rule. External blocklist feeds are not editable.
type BlockRule struct {
	ID   string `json:"id"`
	Rule string `json:"rule"`
}

// Blocking tells whether block lists are applied. Nil on servers before 0.1.12.
type Blocking struct {
	Enabled     bool   `json:"enabled"`
	PausedUntil *int64 `json:"paused_until"`
}
type TopName struct {
	Name  string `json:"name"`
	Count uint64 `json:"count"`
}
type TopClient struct {
	Client string `json:"client"`
	Count  uint64 `json:"count"`
}

// Top is what a server was asked most in the last minutes.
type Top struct {
	Enabled           bool        `json:"enabled"`
	Seconds           uint64      `json:"seconds"`
	Queries           uint64      `json:"queries"`
	SampledEvery      uint32      `json:"sampled_every"`
	ClientsAnonymized bool        `json:"clients_anonymized"`
	Names             []TopName   `json:"names"`
	Blocked           []TopName   `json:"blocked"`
	NXDomain          []TopName   `json:"nxdomain"`
	Failed            []TopName   `json:"failed"`
	Clients           []TopClient `json:"clients"`
}
type Finding struct {
	Level  string `json:"level"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// ZoneCheck compares a zone with its name servers and its parent zone.
type ZoneCheck struct {
	Serial      uint32    `json:"serial"`
	Signed      bool      `json:"signed"`
	Errors      int       `json:"errors"`
	Warnings    int       `json:"warnings"`
	Findings    []Finding `json:"findings"`
	NameServers []struct {
		Name      string `json:"name"`
		Resolved  bool   `json:"resolved"`
		Addresses []struct {
			Address string  `json:"address"`
			State   string  `json:"state"`
			Serial  *uint32 `json:"serial"`
			MS      float64 `json:"ms"`
		} `json:"addresses"`
	} `json:"nameservers"`
	Parent *struct {
		Zone string   `json:"zone"`
		NS   []string `json:"ns"`
	} `json:"parent"`
	DS        *[]string `json:"ds"`
	Unchecked struct {
		Names     int  `json:"names"`
		MoreNames bool `json:"more_names"`
	} `json:"unchecked"`
}

// FoundRecord is a record with the zone it is in.
type FoundRecord struct {
	Record
	Zone     string `json:"zone"`
	Editable bool   `json:"editable"`
	Reason   string `json:"reason"`
}
type Found struct {
	Items []FoundRecord `json:"items"`
	Total int           `json:"total"`
}

// Replaced is the preview or the result of replacing a value in all zones.
type Replaced struct {
	DryRun  bool `json:"dry_run"`
	Records int  `json:"records"`
	Failed  int  `json:"failed"`
	Zones   []struct {
		Zone      string  `json:"zone"`
		Serial    uint32  `json:"serial"`
		NewSerial *uint32 `json:"new_serial"`
		Error     string  `json:"error"`
		Records   []struct {
			Before Record `json:"before"`
			After  Record `json:"after"`
		} `json:"records"`
	} `json:"zones"`
	Other []FoundRecord `json:"other"`
}
