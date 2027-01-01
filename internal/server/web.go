package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/multiserver"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/telemetry"
)

//go:embed web/templates/*.gohtml web/templates/pages/*.gohtml web/static/* web/static/vendor/*
var assets embed.FS

type PageData struct {
	Status                 easydns.Status
	Health                 easydns.Health
	Stats                  easydns.Stats
	Cache                  easydns.Cache
	Zone                   easydns.Zone
	Zones                  []easydns.Zone
	Records                []easydns.Record
	Record                 easydns.Record
	HideDNSSEC             bool
	RecordsNextURL         string
	RecordsPrevURL         string
	Pagination             easydns.Pagination
	DNSSECInfo             *easydns.DNSSECInfo
	TransferRetentionDays  int
	TransferCount          int
	TransferPage           int
	TransferPages          int
	Transfers              []easydns.Transfer
	Upstreams              []easydns.UpstreamGroup
	Policies               easydns.Policies
	Blocklists             easydns.Blocklists
	BlockRules             []easydns.BlockRule
	RefreshJob             map[string]any
	Decision               *easydns.Decision
	ListCheck              *ListCheck
	QueryLogConfig         map[string]any
	QueryLogStatus         map[string]any
	QueryLogResolverStatus map[string]any
	QueryLogZoneStatus     map[string]any
	QueryLogStream         string
	QueryLogItems          []map[string]any
	QueryLogNextURL        string
	QueryLogHasMore        bool
	QueryLogRotated        bool
	APIDiagnostics         []APICheck
	APIAdvertised          int
	APIExpected            int
	APIVersion             string
	LoggingAPISupported    bool
	LoggingAPIMessage      string
	APIError               string
	Preflight              *easydns.ConfigPreflight
	PreflightError         string
	Audit                  []easydns.AuditItem
	Query                  *easydns.QueryResult
	Form                   map[string]string
	Filter                 map[string]string
	ETag                   string
	ZoneURL                string
	IsPrimary              bool
	Error                  string
	Success                string
	ReloadRequired         []string
	ReloadZoneErrors       []string
	Action                 string
	Tab                    string
	FieldErrors            map[string]string
	RetentionDays          int
	SamplingCount          int
	SamplingTime           time.Time
	SamplingError          string
	LastRate               string
	RecentQueryRate        *float64
	ServerProbes           []multiserver.Probe
	Comparisons            []multiserver.Comparison
	ManagedNode            multiserver.Node
	CompareZone            string
	PrimarySerial          string
	ServerHealthy          int
	MetricsMode            string
	MetricNodes            []FleetMetricsNode
	MetricTotals           easydns.Stats
	MetricOnline           int
	MetricTotal            int
	MetricHasCache         bool
	Headline               string
	History                []ZoneVersion
	HistoryNote            string
	HistoryKept            int
	HistoryTotal           int
	HistoryOldest          uint32
	Restore                *VersionRestore
	StartNote, Pending     string
	StartZones, Delayed    []StartZone
	ZoneTotal, LateTotal   int
	PrimaryTotal           int
	SecondaryTotal         int
	Route                  []RouteStop
	Blocking               *easydns.Blocking
	Minutes                int
	Top                    *easydns.Top
	TopLists               []TopList
	ActivityNote           string
	Check                  *easydns.ZoneCheck
	CheckNote              string
	Problems               []Problem
	Found                  *easydns.Found
	IsAddress              bool
	Replaced               *easydns.Replaced
	Signing                *easydns.ZoneDNSSEC
	SigningNote            string
	Updates                *easydns.UpdateRules
	UpdatesNote            string
	Keys                   []easydns.TSIGKey
	KeysNote               string
	NewKey                 *easydns.TSIGKey
	Exceptions             *easydns.UncheckedDomains
	ExceptionsNote         string
}
type PageView struct {
	Title, Subtitle, Page, Active, Breadcrumb, User, CSRF, Message, MessageType string
	Data                                                                        PageData
	Body                                                                        template.HTML
	BuildVersion                                                                string
	MultiServer                                                                 bool
	CanEditMultiServer, LocalRoleConfigured                                     bool
	Nodes                                                                       []multiserver.Node
	SelectedNode                                                                multiserver.Node
	Theme, CurrentPath                                                          string
	Sections                                                                    []NavSection
	SecureCookie, UnknownProxy                                                  bool
	SessionCount                                                                int
}

type Server struct {
	cfg           config.Config
	api           *easydns.Client
	telemetry     *telemetry.History
	auth          *auth
	templates     map[string]*template.Template
	nodes         *multiserver.Registry
	selectedNode  multiserver.Node
	historyDB     *statekv.DB
	retentionDays int
}

var recordTypes = []string{"A", "AAAA", "CNAME", "MX", "TXT", "NS", "PTR", "SRV", "CAA", "DS", "DNSKEY", "TLSA", "SSHFP", "NAPTR"}

func funcs() template.FuncMap {
	return template.FuncMap{
		"asset": assetURL,
		"chart": func(id, title, description string) map[string]string {
			return map[string]string{"ID": id, "Title": title, "Description": description}
		},
		"filterRecordTypes": func() []string {
			return []string{"A", "AAAA", "CNAME", "ANAME", "MX", "TXT", "NS", "SOA", "PTR", "SRV", "CAA", "DS", "DNSKEY", "RRSIG", "NSEC", "NSEC3", "NSEC3PARAM", "CDS", "CDNSKEY", "TLSA", "SSHFP", "NAPTR"}
		},
		"recordTypes": func() []string {
			return recordTypes
		},
		// Types that can be added to a zone; servers before 0.1.14 store ANAME but do not
		// answer with the addresses of its target.
		"zoneRecordTypes": func(z easydns.Zone) []string {
			if !z.Since0114() {
				return recordTypes
			}
			i := slices.Index(recordTypes, "CNAME") + 1
			return slices.Insert(slices.Clone(recordTypes), i, "ANAME")
		},
		"signingAlgorithms": func() []Choice {
			return []Choice{{"ecdsap256", "ECDSA P-256, accepted everywhere"}, {"ed25519", "Ed25519, shorter, not at every registrar"}, {"ecdsap384", "ECDSA P-384"}, {"ed448", "Ed448, few resolvers check it"}}
		},
		"keyAlgorithms": func() []Choice {
			return []Choice{{"hmac-sha256", "HMAC-SHA256"}, {"hmac-sha384", "HMAC-SHA384"}, {"hmac-sha512", "HMAC-SHA512"}, {"hmac-md5", "HMAC-MD5, only for old devices such as MikroTik"}}
		},
		"updateMatches": func() []Choice {
			return []Choice{{"name", "exactly this name"}, {"subdomain", "this name and all below it"}, {"wildcard", "only names below it"}, {"zonesub", "every name in the zone"}}
		},
		"exceptionTimes": func() []Choice {
			return []Choice{{"60", "1 hour"}, {"1440", "1 day"}, {"10080", "1 week"}, {"43200", "30 days"}, {"0", "until I remove it"}}
		},
		"blockActions":        func() []string { return []string{"nxdomain", "refused", "null", "address", "nodata"} },
		"listViewResolutions": func() []string { return []string{"inherit", "refuse", "recursive", "forward", "forwardthenrecursive"} },
		"auditSizes":          func() []int { return []int{25, 50, 100, 250, 500, 1000} },
		"inc":                 func(v int) int { return v + 1 },
		"dec":                 func(v int) int { return v - 1 },
		"multiply":            func(a, b int) int { return a * b },
		"int": func(v any) string {
			var n string
			switch t := v.(type) {
			case int:
				n = strconv.Itoa(t)
			case int64:
				n = strconv.FormatInt(t, 10)
			case *uint64:
				if t != nil {
					n = strconv.FormatUint(*t, 10)
				}
			case uint32:
				n = strconv.FormatUint(uint64(t), 10)
			case uint64:
				n = strconv.FormatUint(t, 10)
			default:
				n = fmt.Sprint(v)
			}
			neg := ""
			if strings.HasPrefix(n, "-") {
				neg = "-"
				n = n[1:]
			}
			for i := len(n) - 3; i > 0; i -= 3 {
				n = n[:i] + "," + n[i:]
			}
			return neg + n
		},
		"pct": func(v float64) string { return fmt.Sprintf("%.1f%%", v*100) },
		"ms":  func(v float64) string { return fmt.Sprintf("%.1f ms", v*1000) },
		"float": func(v any) string {
			switch x := v.(type) {
			case float64:
				return fmt.Sprintf("%.1f", x)
			case *float64:
				if x != nil {
					return fmt.Sprintf("%.1f", *x)
				}
			}
			return "none"
		},
		"uptime": func(v uint64) string {
			d := v / 86400
			h := (v % 86400) / 3600
			m := (v % 3600) / 60
			return fmt.Sprintf("%dd %dh %dm", d, h, m)
		},
		"when": func(unix int64) string {
			if unix == 0 {
				return "none"
			}
			return time.Unix(unix, 0).Local().Format("2006-01-02 15:04:05")
		},
		"anytime": func(v any) string {
			n, ok := v.(float64)
			if !ok || n <= 0 {
				return "never"
			}
			return time.Unix(int64(n), 0).Local().Format("2006-01-02 15:04:05")
		},
		"stamp": func(v *int64) string {
			if v == nil {
				return ""
			}
			return time.Unix(*v, 0).Local().Format("2006-01-02 15:04")
		},
		"ranked": ranked,
		"sum": func(m map[string]uint64) (n uint64) {
			for _, v := range m {
				n = saturatingAdd(n, v)
			}
			return n
		},
		"bytes": func(v uint64) string {
			if v < 1<<20 {
				return fmt.Sprintf("%d KiB", v>>10)
			}
			return fmt.Sprintf("%d MiB", v>>20)
		},
		"zoneurl": func(v string) string { return "/zones/" + easydns.Escape(v) },
		"join":    strings.Join,
		"has": func(values []string, name string) bool {
			for _, v := range values {
				if v == name {
					return true
				}
			}
			return false
		},
		"item": func(v any) map[string]any { m, _ := v.(map[string]any); return m },
		"list": func(v any) []any { x, _ := v.([]any); return x },
		"get": func(m map[string]any, k string) any {
			if m == nil {
				return "none"
			}
			v, ok := m[k]
			if !ok || v == nil {
				return "none"
			}
			return v
		},
		"string": func(v any) string {
			if v == nil {
				return "none"
			}
			switch t := v.(type) {
			case string:
				return t
			case []any:
				parts := make([]string, 0, len(t))
				for _, x := range t {
					parts = append(parts, fmt.Sprint(x))
				}
				return strings.Join(parts, ", ")
			case map[string]any:
				raw, _ := json.Marshal(t)
				return string(raw)
			default:
				return fmt.Sprint(t)
			}
		},
		"boardtime": boardTime,
		"clock":     func(unix int64) string { return boardTime(time.Unix(unix, 0)) },
		"relname":   relativeName,
		"serial": func(v *uint32) string {
			if v == nil {
				return ""
			}
			return strconv.FormatUint(uint64(*v), 10)
		},
		"minutes": func() []int { return activityMinutes },
		"until": func(b *easydns.Blocking) string {
			if b == nil || b.PausedUntil == nil {
				return ""
			}
			return time.Unix(*b.PausedUntil, 0).Local().Format("15:04")
		},
		"ttl":        ttlText,
		"span":       func(v uint64) string { return span(time.Duration(v) * time.Second) },
		"safeurl":    safeURL,
		"every":      everyText,
		"listkey":    listKey,
		"blockTypes": func() []string { return blockTypes },
		"redact":     redactURLs,
		"asjson":     func(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) },
		"lower":      strings.ToLower,
		"eqkind":     strings.EqualFold,
		"selectval": func(m map[string]string, k string) string {
			if m == nil {
				return ""
			}
			return m[k]
		},
		"statusclass": func(v string) string {
			v = strings.ToLower(v)
			if v == "noerror" || v == "ok" || v == "healthy" || v == "loaded" {
				return "ok"
			}
			if strings.Contains(v, "fail") || strings.Contains(v, "error") || strings.Contains(v, "expired") || strings.Contains(v, "not loaded") || strings.Contains(v, "reject") || strings.Contains(v, "refused") || strings.Contains(v, "denied") {
				return "danger"
			}
			if strings.Contains(v, "pend") || strings.Contains(v, "degrad") || strings.Contains(v, "warning") {
				return "warn"
			}
			return "ok"
		},
		"notempty": func(v string) bool { return strings.TrimSpace(v) != "" },
	}
}

// Choice is an option of a select: what is sent and what is shown.
type Choice struct{ Value, Text string }

// Counted is one line of a breakdown.
type Counted struct {
	Name  string
	Count uint64
}

// ranked sorts counters by size and leaves out what never happened.
func ranked(m map[string]uint64) []Counted {
	var out []Counted
	for k, v := range m {
		if v > 0 {
			out = append(out, Counted{k, v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Count > out[j].Count || out[i].Count == out[j].Count && out[i].Name < out[j].Name
	})
	return out
}

// A feed URL can carry a token in its query, login or fragment. Show where the
// list comes from without those parts.
func safeURL(v any) string {
	raw, ok := v.(string)
	if !ok || raw == "" {
		return "none"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "hidden, not a readable URL"
	}
	shown := u.Scheme + "://" + u.Host + u.EscapedPath()
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		shown += " (rest hidden)"
	}
	return shown
}

var urlInText = regexp.MustCompile(`https?://[^\s"'<>]+`)

func redactURLs(v any) string {
	return urlInText.ReplaceAllStringFunc(fmt.Sprint(v), func(u string) string { return safeURL(u) })
}

func loadTemplates() (map[string]*template.Template, error) {
	names, err := fs.Glob(assets, "web/templates/pages/*.gohtml")
	if err != nil {
		return nil, err
	}
	pages := make(map[string]*template.Template)
	for _, name := range names {
		page := strings.TrimSuffix(strings.TrimPrefix(name, "web/templates/pages/"), ".gohtml")
		if pages[page], err = template.New("base").Funcs(funcs()).ParseFS(assets, "web/templates/base.gohtml", name); err != nil {
			return nil, fmt.Errorf("template %s: %w", page, err)
		}
	}
	return pages, nil
}
