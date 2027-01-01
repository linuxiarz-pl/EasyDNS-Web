package server

import (
	"net/http"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// APICheck is a method advertised by the selected EasyDNS instance.
// A positive result is contract discovery, NOT a live execution or auth test.
type APICheck struct {
	Area, Name, Method, Path string
	Supported                bool
}

// Deliberately explicit: do not infer DNS/cluster features from GUI routes or
// fabricate endpoint availability. /openapi.json is the native contract.
var requiredAPIChecks = []APICheck{
	{Area: "Status", Name: "Service health", Method: "GET", Path: "/health"},
	{Area: "Status", Name: "Service state", Method: "GET", Path: "/status"},
	{Area: "Status", Name: "DNS counters", Method: "GET", Path: "/stats"},
	{Area: "Zones", Name: "List zones", Method: "GET", Path: "/zones"},
	{Area: "Zones", Name: "Create Primary / Secondary", Method: "POST", Path: "/zones"},
	{Area: "Zones", Name: "Zone details / ownership", Method: "GET", Path: "/zones/{zone}"},
	{Area: "Zones", Name: "Modify zone settings", Method: "PUT", Path: "/zones/{zone}/settings"},
	{Area: "Zones", Name: "Export zone snapshot", Method: "GET", Path: "/zones/{zone}/file"},
	{Area: "Zones", Name: "Replace zone", Method: "PUT", Path: "/zones/{zone}"},
	{Area: "Zones", Name: "Remove zone", Method: "DELETE", Path: "/zones/{zone}"},
	{Area: "Records", Name: "List records", Method: "GET", Path: "/zones/{zone}/records"},
	{Area: "Records", Name: "Create record", Method: "POST", Path: "/zones/{zone}/records"},
	{Area: "Records", Name: "Read record by ID", Method: "GET", Path: "/zones/{zone}/records/{id}"},
	{Area: "Records", Name: "Modify record", Method: "PUT", Path: "/zones/{zone}/records/{id}"},
	{Area: "Records", Name: "Delete record", Method: "DELETE", Path: "/zones/{zone}/records/{id}"},
	{Area: "Records", Name: "Save several changes together", Method: "POST", Path: "/zones/{zone}/records/batch"},
	{Area: "Zones", Name: "Zone history", Method: "GET", Path: "/zones/{zone}/history"},
	{Area: "Zones", Name: "Restore an earlier version", Method: "POST", Path: "/zones/{zone}/restore"},
	{Area: "Zones", Name: "Check a zone", Method: "GET", Path: "/zones/{zone}/check"},
	{Area: "Records", Name: "Search all zones", Method: "GET", Path: "/records/search"},
	{Area: "Records", Name: "Replace in all zones", Method: "POST", Path: "/records/replace"},
	{Area: "Status", Name: "Most asked names", Method: "GET", Path: "/stats/top"},
	{Area: "Policies", Name: "Pause blocking", Method: "POST", Path: "/policies/pause"},
	{Area: "DNSSEC", Name: "DNSSEC of a zone", Method: "GET", Path: "/zones/{zone}/dnssec"},
	{Area: "DNSSEC", Name: "Sign a zone, change its keys", Method: "PUT", Path: "/zones/{zone}/dnssec"},
	{Area: "DNSSEC", Name: "Stop signing a zone", Method: "DELETE", Path: "/zones/{zone}/dnssec"},
	{Area: "DNSSEC", Name: "Confirm a DS record", Method: "POST", Path: "/zones/{zone}/dnssec/ds-seen"},
	{Area: "DNSSEC", Name: "Validation exceptions", Method: "GET", Path: "/dnssec/negative-trust-anchors"},
	{Area: "DNSSEC", Name: "Set an exception", Method: "PUT", Path: "/dnssec/negative-trust-anchors/{domain}"},
	{Area: "DNSSEC", Name: "Remove an exception", Method: "DELETE", Path: "/dnssec/negative-trust-anchors/{domain}"},
	{Area: "Keys", Name: "List TSIG keys", Method: "GET", Path: "/keys"},
	{Area: "Keys", Name: "Create a TSIG key", Method: "POST", Path: "/keys"},
	{Area: "Keys", Name: "Renew a TSIG key", Method: "POST", Path: "/keys/{name}/rotate"},
	{Area: "Keys", Name: "Delete a TSIG key", Method: "DELETE", Path: "/keys/{name}"},
	{Area: "Keys", Name: "Update rules of a zone", Method: "GET", Path: "/zones/{zone}/update-rules"},
	{Area: "Keys", Name: "Change update rules", Method: "PUT", Path: "/zones/{zone}/update-rules"},
	{Area: "Transfers", Name: "Synchronize Secondary", Method: "POST", Path: "/zones/{zone}/sync"},
	{Area: "Transfers", Name: "Send NOTIFY", Method: "POST", Path: "/zones/{zone}/notify"},
	{Area: "Transfers", Name: "Transfer history", Method: "GET", Path: "/zones/{zone}/transfers"},
	{Area: "Resolver", Name: "Query diagnostics", Method: "GET", Path: "/query"},
	{Area: "Resolver", Name: "Cache statistics", Method: "GET", Path: "/cache"},
	{Area: "Resolver", Name: "Cache control", Method: "DELETE", Path: "/cache"},
	{Area: "Resolver", Name: "List upstreams", Method: "GET", Path: "/upstreams"},
	{Area: "Resolver", Name: "Create upstream", Method: "POST", Path: "/upstreams"},
	{Area: "Resolver", Name: "Edit upstream", Method: "PUT", Path: "/upstreams/{id}"},
	{Area: "Resolver", Name: "Delete upstream", Method: "DELETE", Path: "/upstreams/{id}"},
	{Area: "Policies", Name: "Read policy", Method: "GET", Path: "/policies"},
	{Area: "Policies", Name: "Edit policy", Method: "PUT", Path: "/policies"},
	{Area: "Policies", Name: "Create/update named ACL", Method: "PUT", Path: "/policies/acls/{name}"},
	{Area: "Policies", Name: "Remove named ACL", Method: "DELETE", Path: "/policies/acls/{name}"},
	{Area: "Policies", Name: "Create/update DNS view", Method: "PUT", Path: "/policies/views/{name}"},
	{Area: "Policies", Name: "Remove DNS view", Method: "DELETE", Path: "/policies/views/{name}"},
	{Area: "Policies", Name: "Set rate limits", Method: "PUT", Path: "/policies/rate-limit"},
	{Area: "Policies", Name: "Reset rate limits", Method: "DELETE", Path: "/policies/rate-limit"},
	{Area: "Policies", Name: "Blocklist overview", Method: "GET", Path: "/blocklists"},
	{Area: "Policies", Name: "Is a name blocked", Method: "GET", Path: "/policies/effective"},
	{Area: "Policies", Name: "Check a blocklist", Method: "POST", Path: "/blocklists/{id}/validate"},
	{Area: "Policies", Name: "Create blocklist rule", Method: "POST", Path: "/blocklists"},
	{Area: "Policies", Name: "Blocklist rules", Method: "GET", Path: "/blocklists/rules"},
	{Area: "Policies", Name: "Modify blocklist rule", Method: "PUT", Path: "/blocklists/rules/{id}"},
	{Area: "Policies", Name: "Remove blocklist rule", Method: "DELETE", Path: "/blocklists/rules/{id}"},
	{Area: "Operations", Name: "Audit events", Method: "GET", Path: "/audit"},
	{Area: "Operations", Name: "Reload configuration", Method: "POST", Path: "/config/reload"},
	{Area: "Operations", Name: "Configuration preflight", Method: "GET", Path: "/config/check"},
}

func (s *Server) apiDiagnostics(w http.ResponseWriter, r *http.Request) {
	d := PageData{}
	var spec struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := s.get(r.Context(), "/api/v1/openapi.json", &spec); err != nil {
		d.APIError = "Cannot read native API contract: " + err.Error()
	} else {
		d.APIVersion = strings.TrimSpace(spec.Info.Version)
		d.APIExpected = len(requiredAPIChecks)
		for _, requirement := range requiredAPIChecks {
			check := requirement
			_, check.Supported = spec.Paths["/api/v1"+check.Path][strings.ToLower(check.Method)]
			if check.Supported {
				d.APIAdvertised++
			}
			d.APIDiagnostics = append(d.APIDiagnostics, check)
		}
	}
	var preflight easydns.ConfigPreflight
	if err := s.get(r.Context(), "/api/v1/config/check", &preflight); err != nil {
		d.PreflightError = "Configuration preflight unavailable: " + err.Error()
	} else {
		d.Preflight = &preflight
	}
	// EasyDNS 0.1.9 implements logging routes but does not publish them in its
	// native OpenAPI path list. Probe the read-only overview separately rather
	// than falsely labeling working logging endpoints as "Missing".
	var logging struct {
		ResolverQuery  map[string]any `json:"resolver_query"`
		ResolverStatus map[string]any `json:"resolver_status"`
		ZoneQuery      map[string]any `json:"zone_query"`
		ZoneStatus     map[string]any `json:"zone_status"`
	}
	if err := s.get(r.Context(), "/api/v1/logging", &logging); err != nil {
		d.LoggingAPIMessage = "Cannot read query-logging overview: " + err.Error()
	} else if logging.ResolverQuery == nil || logging.ResolverStatus == nil || logging.ZoneQuery == nil || logging.ZoneStatus == nil {
		d.LoggingAPIMessage = "Selected EasyDNS server does not expose both 0.1.9 query-logging streams."
	} else {
		d.LoggingAPISupported = true
		d.LoggingAPIMessage = "Resolver-query and zone-query configuration and status are available. History access still requires an administrator token."
	}
	s.render(w, r, "api-diagnostics", "API diagnostics", "Inspect the selected server's advertised REST contract and check its on-disk configuration without reloading.", "configuration", "SYSTEM / CONFIGURATION / API DIAGNOSTICS", d)
}
