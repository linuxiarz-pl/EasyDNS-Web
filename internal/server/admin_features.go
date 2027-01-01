package server

// DNS blocklist source, policy and query-log views. Every write goes through the
// EasyDNS API for validation, auditing and runtime hot-reload; CSRF is enforced
// centrally in authorized() before any of these handlers can run.
import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

func validSourceID(s string) bool {
	if len(s) == 0 || len(s) > 63 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *Server) sourceForm(w http.ResponseWriter, r *http.Request, id string) {
	d := PageData{Form: map[string]string{"format": "auto", "enabled": "true"}}
	title, mode := "New blocklist source", "create"
	if id != "" {
		if !validSourceID(id) {
			http.NotFound(w, r)
			return
		}
		var detail struct {
			Source     map[string]any `json:"source"`
			APIManaged bool           `json:"api_managed"`
		}
		if err := s.get(r.Context(), "/api/v1/blocklists/"+id, &detail); err != nil {
			d.Error = err.Error()
		} else if !detail.APIManaged {
			d.Error = "This blocklist is managed in the server configuration; edit its YAML file."
		}
		d.Form["id"] = id
		for _, name := range []string{"name", "format", "description", "category", "update_interval"} {
			if val, ok := detail.Source[name].(string); ok {
				d.Form[name] = val
			}
		}
		d.Form["update_interval"] = everyText(detail.Source["update_interval"])
		if types, ok := detail.Source["types"].([]any); ok {
			var names []string
			for _, t := range types {
				names = append(names, fmt.Sprint(t))
			}
			d.Form["types"] = strings.Join(names, " ")
		}
		if val, ok := detail.Source["enabled"].(bool); ok && !val {
			d.Form["enabled"] = "false"
		}
		// Never render the remote URL's query credentials in the editable form.
		if v, ok := detail.Source["url"].(string); ok && v != "" {
			d.Form["existing_url"] = "configured (enter a new URL only to replace)"
		}
		if v, ok := detail.Source["file"].(string); ok && v != "" {
			d.Form["existing_file"] = v
		}
		mode, title = "edit", "Edit blocklist source"
	}
	d.Action = mode
	s.render(w, r, "source-form", title, "Create and edit DNS-only sources. Remote feeds require HTTPS.", "blocklists", "RESOLUTION / BLOCKLISTS / SOURCE", d)
}

func (s *Server) sourceSave(w http.ResponseWriter, r *http.Request, id string) {
	d := PageData{Action: "create", Form: formValues(r, "id", "name", "url", "file", "format", "description", "category", "update_interval", "types", "enabled")}
	// An unchecked HTML checkbox is omitted from the POST body.
	d.Form["enabled"] = "false"
	if r.FormValue("enabled") == "true" {
		d.Form["enabled"] = "true"
	}
	if id != "" {
		d.Action = "edit"
		d.Form["id"] = id
	}
	target := strings.TrimSpace(d.Form["id"])
	if !validSourceID(target) {
		d.Error = "Source ID must be 1–63 ASCII letters, numbers, - or _."
	}
	if strings.TrimSpace(d.Form["name"]) == "" {
		d.Error = "Source name is required."
	}
	if d.Form["format"] == "" {
		d.Form["format"] = "auto"
	}
	types, ok := listTypes(d.Form["types"])
	if !ok && d.Error == "" {
		d.Error = "Write record types like AAAA or HTTPS, separated by spaces."
	}
	if d.Error == "" {
		body := map[string]any{"name": d.Form["name"], "format": d.Form["format"], "description": d.Form["description"], "category": d.Form["category"]}
		if d.Form["update_interval"] != "" {
			body["update_interval"] = d.Form["update_interval"]
		}
		if len(types) > 0 || id != "" {
			body["types"] = types
		}
		remote, local := strings.TrimSpace(d.Form["url"]), strings.TrimSpace(d.Form["file"])
		endpoint, method := "/api/v1/blocklists", "POST"
		if id == "" {
			if (remote == "") == (local == "") {
				d.Error = "Specify exactly one remote HTTPS URL or local file."
			}
			body["id"] = target
			if remote != "" {
				body["url"] = remote
			} else {
				body["file"] = local
			}
			body["enabled"] = d.Form["enabled"] == "true"
		} else {
			method, endpoint = "PATCH", endpoint+"/"+target
			if remote != "" {
				body["url"] = remote
				body["file"] = nil
			}
			if local != "" {
				body["file"] = local
				body["url"] = nil
			}
			body["enabled"] = d.Form["enabled"] == "true"
		}
		if d.Error == "" {
			if err := s.api.Write(r.Context(), method, endpoint, body, "", nil); err != nil {
				d.Error = err.Error()
			} else {
				redirect(w, r, "/blocklists?notice=source-updated")
				return
			}
		}
	}
	s.render(w, r, "source-form", "Blocklist source", "Correct the source details and retry.", "blocklists", "RESOLUTION / BLOCKLISTS / SOURCE", d)
}

func (s *Server) sourceAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/blocklists/sources/"), "/")
	if len(parts) != 2 || !validSourceID(parts[0]) {
		http.NotFound(w, r)
		return
	}
	id, action := parts[0], parts[1]
	switch {
	case action == "edit" && r.Method == http.MethodGet:
		s.sourceForm(w, r, id)
	case action == "edit" && r.Method == http.MethodPost:
		s.sourceSave(w, r, id)
	case action == "delete" && r.Method == http.MethodGet:
		s.render(w, r, "manage-confirm", "Remove blocklist source", "This permanently removes the API-managed source definition.", "blocklists", "RESOLUTION / BLOCKLISTS / REMOVE",
			PageData{Action: "source", Form: map[string]string{"id": id, "target": "/blocklists/sources/" + id + "/delete", "back": "/blocklists"}})
	case action == "delete" && r.Method == http.MethodPost:
		if r.FormValue("confirm") != id {
			http.Error(w, "Confirm by entering the exact source ID", http.StatusBadRequest)
			return
		}
		if err := s.api.Write(r.Context(), "DELETE", "/api/v1/blocklists/"+id, nil, "", nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirect(w, r, "/blocklists?notice=source-deleted")
	case action == "check" && r.Method == http.MethodPost:
		s.sourceCheck(w, r, id)
	case (action == "enable" || action == "disable" || action == "refresh") && r.Method == http.MethodPost:
		var job, body any
		if action == "refresh" && r.FormValue("force") == "true" {
			body = map[string]bool{"force": true}
		}
		if err := s.api.Write(r.Context(), "POST", "/api/v1/blocklists/"+id+"/"+action, body, "", &job); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if action == "refresh" {
			var j struct {
				JobID string `json:"job_id"`
			}
			b, _ := json.Marshal(job)
			_ = json.Unmarshal(b, &j)
			if j.JobID != "" {
				redirect(w, r, "/blocklists?job="+url.QueryEscape(j.JobID))
				return
			}
		}
		redirect(w, r, "/blocklists?notice=source-updated")
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) sourcesRefreshAll(w http.ResponseWriter, r *http.Request) {
	var result struct {
		JobID string `json:"job_id"`
	}
	if err := s.api.Write(r.Context(), "POST", "/api/v1/blocklists/refresh", map[string]any{"force": r.FormValue("force") == "true"}, "", &result); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if result.JobID != "" {
		redirect(w, r, "/blocklists?job="+url.QueryEscape(result.JobID))
		return
	}
	redirect(w, r, "/blocklists")
}

// queryLogStream is a strict allowlist: never let a browser choose arbitrary
// upstream API paths. The two native EasyDNS 0.1.9 loggers are independent.
func queryLogStream(stream string) bool {
	return stream == "resolver-query" || stream == "zone-query"
}

func (s *Server) queryLogPage(w http.ResponseWriter, r *http.Request) {
	stream := r.URL.Query().Get("stream")
	if stream == "" {
		stream = "resolver-query"
	}
	if !queryLogStream(stream) {
		http.Error(w, "Unknown query log stream", http.StatusBadRequest)
		return
	}
	d := PageData{
		QueryLogStream: stream,
		Form: map[string]string{
			"qname": r.URL.Query().Get("qname"), "qtype": r.URL.Query().Get("qtype"),
			"client": r.URL.Query().Get("client"), "rcode": r.URL.Query().Get("rcode"),
			"decision": r.URL.Query().Get("decision"), "source": r.URL.Query().Get("source"),
		},
	}
	var overview struct {
		ResolverQuery  map[string]any `json:"resolver_query"`
		ResolverStatus map[string]any `json:"resolver_status"`
		ZoneQuery      map[string]any `json:"zone_query"`
		ZoneStatus     map[string]any `json:"zone_status"`
	}
	if err := s.get(r.Context(), "/api/v1/logging", &overview); err != nil {
		d.Error = "Query logging configuration: " + err.Error()
	} else {
		d.QueryLogResolverStatus, d.QueryLogZoneStatus = overview.ResolverStatus, overview.ZoneStatus
		if stream == "resolver-query" {
			d.QueryLogConfig, d.QueryLogStatus = overview.ResolverQuery, overview.ResolverStatus
		} else {
			d.QueryLogConfig, d.QueryLogStatus = overview.ZoneQuery, overview.ZoneStatus
		}
		if d.QueryLogConfig == nil || d.QueryLogStatus == nil {
			d.Error = "Selected EasyDNS server does not expose the 0.1.9 resolver-query / zone-query logging API."
		} else {
			var history struct {
				Items      []map[string]any `json:"items"`
				NextCursor *string          `json:"next_cursor"`
				HasMore    bool             `json:"has_more"`
				Rotated    bool             `json:"rotated"`
			}
			q := url.Values{"limit": {"50"}}
			for _, field := range []string{"cursor", "qname", "qtype", "client", "rcode", "decision", "source"} {
				if text := strings.TrimSpace(r.URL.Query().Get(field)); text != "" && len(text) <= 512 {
					q.Set(field, text)
				}
			}
			if err := s.get(r.Context(), "/api/v1/logging/"+stream+"?"+q.Encode(), &history); err != nil {
				d.Error = "Query history (requires an EasyDNS admin token): " + err.Error()
			} else {
				d.QueryLogItems, d.QueryLogHasMore, d.QueryLogRotated = history.Items, history.HasMore, history.Rotated
				if history.HasMore && history.NextCursor != nil && *history.NextCursor != "" {
					q.Set("cursor", *history.NextCursor)
					q.Set("stream", stream)
					d.QueryLogNextURL = "/query-log?" + q.Encode()
				}
			}
		}
	}
	s.render(w, r, "query-log", "DNS query log", "Separate resolver and authoritative-zone streams with bounded log history.", "querylog", "MONITORING / QUERY LOG", d)
}

func (s *Server) queryLogAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/query-log/"), "/")
	if len(parts) != 2 || !queryLogStream(parts[0]) {
		http.NotFound(w, r)
		return
	}
	stream, action := parts[0], parts[1]
	endpoint := "/api/v1/logging/" + stream
	switch action {
	case "enable", "disable", "reopen":
		if err := s.api.Write(r.Context(), "POST", endpoint+"/"+action, nil, "", nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	case "configure":
		var overview struct {
			ResolverQuery map[string]any `json:"resolver_query"`
			ZoneQuery     map[string]any `json:"zone_query"`
		}
		if err := s.get(r.Context(), "/api/v1/logging", &overview); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		q := overview.ResolverQuery
		if stream == "zone-query" {
			q = overview.ZoneQuery
		}
		if q == nil {
			http.Error(w, "Selected query log configuration is unavailable (EasyDNS 0.1.9 required)", http.StatusBadGateway)
			return
		}
		path := strings.TrimSpace(r.FormValue("path"))
		if path == "" {
			http.Error(w, "Query log path must not be empty", http.StatusBadRequest)
			return
		}
		q["path"] = path
		format := r.FormValue("format")
		if format != "jsonl" && format != "text" {
			http.Error(w, "Invalid query log format", http.StatusBadRequest)
			return
		}
		q["format"] = format
		privacy := r.FormValue("anonymize_clients")
		if privacy != "true" && privacy != "false" {
			http.Error(w, "Invalid client anonymization setting", http.StatusBadRequest)
			return
		}
		q["anonymize_clients"] = privacy == "true"
		every, err := strconv.Atoi(strings.TrimSpace(r.FormValue("sample_every")))
		if err != nil || every < 1 || every > 10000 {
			http.Error(w, "Sampling must be between 1 and 10000", http.StatusBadRequest)
			return
		}
		q["sample_every"] = every
		include, ok := q["include"].(map[string]any)
		if !ok {
			http.Error(w, "Selected query log categories are unavailable", http.StatusBadGateway)
			return
		}
		for _, kind := range []string{"allowed", "blocked", "cached", "errors"} {
			include[kind] = r.FormValue("include_"+kind) == "true"
		}
		// PUT takes a complete QueryLoggingConfig, not the /logging wrapper.
		// Keep queue, batching, flush interval and enabled state unchanged.
		if err := s.api.Write(r.Context(), "PUT", endpoint, q, "", nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	redirect(w, r, "/query-log?stream="+stream+"&notice=query-log-updated")
}

func (s *Server) protectionAction(w http.ResponseWriter, r *http.Request) {
	action := r.FormValue("enabled")
	path := "/api/v1/policies/disable"
	if action == "true" {
		path = "/api/v1/policies/enable"
	} else if action != "false" {
		http.Error(w, "Invalid protection state", http.StatusBadRequest)
		return
	}
	if err := s.api.Write(r.Context(), "POST", path, nil, "", nil); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	redirect(w, r, "/policies?notice=policy-updated")
}

func (s *Server) policyClientForm(w http.ResponseWriter, r *http.Request, id string) {
	d := PageData{Action: "create", Form: map[string]string{}}
	if id != "" {
		if !validSourceID(id) {
			http.NotFound(w, r)
			return
		}
		var c map[string]any
		if err := s.get(r.Context(), "/api/v1/policies/clients/"+id, &c); err != nil {
			d.Error = err.Error()
		} else {
			for _, f := range []string{"name", "action"} {
				if v, ok := c[f].(string); ok {
					d.Form[f] = v
				}
			}
			for _, f := range []string{"clients", "blocklists", "block_types"} {
				if values, ok := c[f].([]any); ok {
					var a []string
					for _, v := range values {
						a = append(a, fmt.Sprint(v))
					}
					d.Form[f] = strings.Join(a, "\n")
				}
			}
			if c["exempt"] == true {
				d.Form["exempt"] = "true"
			}
		}
		d.Form["id"] = id
		d.Action = "edit"
	}
	s.render(w, r, "client-policy-form", "Client policy", "First matching client policy applies.", "policies", "RESOLUTION / POLICIES / CLIENT", d)
}

func (s *Server) policyClientSave(w http.ResponseWriter, r *http.Request, id string) {
	d := PageData{Action: "create", Form: formValues(r, "name", "clients", "blocklists", "block_types", "action", "exempt")}
	if id != "" {
		d.Action = "edit"
	}
	name := strings.TrimSpace(d.Form["name"])
	if id != "" && name != id {
		d.Error = "Client policy name cannot be changed while editing."
	}
	if !validSourceID(name) {
		d.Error = "Invalid client policy name."
	}
	if strings.TrimSpace(d.Form["clients"]) == "" {
		d.Error = "At least one client address, CIDR or ACL is required."
	}
	if d.Error == "" {
		body := map[string]any{"name": name, "clients": splitLines(d.Form["clients"]), "blocklists": splitLines(d.Form["blocklists"]), "block_types": splitLines(d.Form["block_types"]), "exempt": d.Form["exempt"] == "true"}
		if d.Form["action"] != "" {
			body["action"] = d.Form["action"]
		}
		method, endpoint := "POST", "/api/v1/policies/clients"
		if id != "" {
			method, endpoint = "PUT", endpoint+"/"+id
		}
		if err := s.api.Write(r.Context(), method, endpoint, body, "", nil); err != nil {
			d.Error = err.Error()
		} else {
			redirect(w, r, "/policies?notice=policy-updated")
			return
		}
	}
	s.render(w, r, "client-policy-form", "Client policy", "Correct the client policy and retry.", "policies", "RESOLUTION / POLICIES / CLIENT", d)
}

func (s *Server) policyClientAction(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/policies/clients/")
	id, action, found := strings.Cut(path, "/")
	if !found || !validSourceID(id) {
		http.NotFound(w, r)
		return
	}
	switch {
	case action == "edit" && r.Method == "GET":
		s.policyClientForm(w, r, id)
	case action == "edit" && r.Method == "POST":
		s.policyClientSave(w, r, id)
	case action == "delete" && r.Method == http.MethodGet:
		s.render(w, r, "manage-confirm", "Remove client policy", "Removing this profile changes effective DNS filtering for its clients.", "policies", "RESOLUTION / POLICIES / REMOVE",
			PageData{Action: "client", Form: map[string]string{"id": id, "target": "/policies/clients/" + id + "/delete", "back": "/policies"}})
	case action == "delete" && r.Method == "POST":
		if r.FormValue("confirm") != id {
			http.Error(w, "Confirm policy name", http.StatusBadRequest)
			return
		}
		if err := s.api.Write(r.Context(), "DELETE", "/api/v1/policies/clients/"+id, nil, "", nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirect(w, r, "/policies?notice=policy-updated")
	default:
		http.NotFound(w, r)
	}
}

// Keep a type reference for early compile-time detection of API model package changes.
var _ = easydns.Blocklists{}
