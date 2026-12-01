package server

// Web handlers for mutable EasyDNS API-overlay resources. These handlers keep
// the existing session, CSRF, selected-server context and backend-only tokens.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

func isOpaqueID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func isResourceName(name string) bool {
	if len(name) == 0 || len(name) > 63 {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (s *Server) getUpstream(r *http.Request, id string) (easydns.Upstream, error) {
	var response struct {
		Items []easydns.UpstreamGroup `json:"items"`
	}
	if e := s.get(r.Context(), "/api/v1/upstreams", &response); e != nil {
		return easydns.Upstream{}, e
	}
	for _, group := range response.Items {
		for _, upstream := range group.Servers {
			if upstream.ID == id && upstream.Editable {
				return upstream, nil
			}
		}
	}
	return easydns.Upstream{}, &easydns.Error{Status: 404, Message: "API-managed upstream not found"}
}

func (s *Server) upstreamAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/upstreams/"), "/")
	if len(parts) != 2 || !isOpaqueID(parts[0]) || (parts[1] != "edit" && parts[1] != "delete") {
		http.NotFound(w, r)
		return
	}
	id, action := parts[0], parts[1]
	u, err := s.getUpstream(r, id)
	if err != nil {
		// GET can still render an explicit API error instead of a silent redirect.
		d := PageData{Error: err.Error(), Form: map[string]string{"id": id}}
		s.render(w, r, "upstream-form", "Upstream", "API-managed upstream operation", "upstreams", "RESOLUTION / UPSTREAMS", d)
		return
	}
	d := PageData{Action: "edit", Form: map[string]string{"id": id, "address": u.Address}}
	if action == "edit" {
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			if e := r.ParseForm(); e != nil {
				http.Error(w, "Invalid form", 400)
				return
			}
			d.Form["address"] = strings.TrimSpace(r.FormValue("address"))
			if d.Form["address"] == "" {
				d.Error = "Upstream address is required."
			} else if e := s.api.Write(r.Context(), "PUT", "/api/v1/upstreams/"+id, map[string]string{"address": d.Form["address"]}, "", nil); e != nil {
				d.Error = e.Error()
			} else {
				redirect(w, r, "/upstreams?notice=upstream-updated")
				return
			}
		}
		s.render(w, r, "upstream-form", "Edit upstream", "Edit an API-managed upstream address.", "upstreams", "RESOLUTION / UPSTREAMS / EDIT", d)
		return
	}
	if r.Method == http.MethodPost {
		if r.FormValue("confirm") != u.Address {
			d.Error = "Type the upstream address exactly to confirm deletion."
		} else if e := s.api.Write(r.Context(), "DELETE", "/api/v1/upstreams/"+id, nil, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/upstreams?notice=upstream-deleted")
			return
		}
	}
	d.Action = "upstream"
	s.render(w, r, "overlay-confirm", "Remove upstream", "Delete one upstream created through the API.", "upstreams", "RESOLUTION / UPSTREAMS / DELETE", d)
}

func (s *Server) getBlockRule(r *http.Request, id string) (easydns.BlockRule, error) {
	var response struct {
		Items []easydns.BlockRule `json:"items"`
	}
	if e := s.get(r.Context(), "/api/v1/blocklists/rules", &response); e != nil {
		return easydns.BlockRule{}, e
	}
	for _, rule := range response.Items {
		if rule.ID == id {
			return rule, nil
		}
	}
	return easydns.BlockRule{}, &easydns.Error{Status: 404, Message: "API-managed rule not found"}
}

func (s *Server) blockRuleAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/blocklists/rules/"), "/")
	if len(parts) != 2 || !isOpaqueID(parts[0]) || (parts[1] != "edit" && parts[1] != "delete") {
		http.NotFound(w, r)
		return
	}
	id, action := parts[0], parts[1]
	rule, err := s.getBlockRule(r, id)
	if err != nil {
		s.render(w, r, "block-form", "Block rule", "API-managed rule", "blocklists", "RESOLUTION / BLOCKLISTS", PageData{Error: err.Error(), Form: map[string]string{"id": id}})
		return
	}
	d := PageData{Action: "edit", Form: map[string]string{"id": id, "rule": rule.Rule}}
	if action == "edit" {
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			if e := r.ParseForm(); e != nil {
				http.Error(w, "Invalid form", 400)
				return
			}
			d.Form["rule"] = strings.TrimSpace(r.FormValue("rule"))
			if d.Form["rule"] == "" || strings.ContainsAny(d.Form["rule"], "\r\n") {
				d.Error = "Enter one valid rule on one line."
			} else if e := s.api.Write(r.Context(), "PUT", "/api/v1/blocklists/rules/"+id, map[string]string{"rule": d.Form["rule"]}, "", nil); e != nil {
				d.Error = e.Error()
			} else {
				redirect(w, r, "/blocklists?notice=rule-updated")
				return
			}
		}
		s.render(w, r, "block-form", "Edit block rule", "Edit an API-managed block rule.", "blocklists", "RESOLUTION / BLOCKLISTS / EDIT", d)
		return
	}
	if r.Method == http.MethodPost {
		if r.FormValue("confirm") != rule.Rule {
			d.Error = "Type the rule text exactly to confirm deletion."
		} else if e := s.api.Write(r.Context(), "DELETE", "/api/v1/blocklists/rules/"+id, nil, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/blocklists?notice=rule-deleted")
			return
		}
	}
	d.Action = "rule"
	d.Form["name"] = rule.Rule
	s.render(w, r, "overlay-confirm", "Remove block rule", "Delete one rule created through the API.", "blocklists", "RESOLUTION / BLOCKLISTS / DELETE", d)
}

func (s *Server) aclForm(w http.ResponseWriter, r *http.Request, name string) {
	d := PageData{Action: "new", Form: map[string]string{"name": name}}
	if name != "" {
		d.Action = "edit"
		var p easydns.Policies
		if e := s.get(r.Context(), "/api/v1/policies", &p); e != nil {
			d.Error = e.Error()
		} else if !containsString(p.APIManagedACLs, name) {
			d.Error = "ACL is file-configured or does not exist; only API-managed ACLs can be edited."
		} else {
			d.Form["clients"] = joinStrings(p.ACLs[name])
		}
	}
	s.render(w, r, "acl-form", "Named ACL", "Create or edit an API-owned ACL.", "acl", "RESOLUTION / ACL / EDIT", d)
}

func containsString(items []string, name string) bool {
	for _, item := range items {
		if item == name {
			return true
		}
	}
	return false
}

func (s *Server) aclSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	d := PageData{Form: formValues(r, "name", "clients"), Action: "new"}
	if !isResourceName(name) {
		d.Error = "ACL name must contain only letters, digits, hyphens or underscores (max 63)."
	} else {
		body := map[string]any{"clients": splitLines(d.Form["clients"])}
		if e := s.api.Write(r.Context(), "PUT", "/api/v1/policies/acls/"+easydns.Escape(name), body, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/acl?notice=acl-saved")
			return
		}
	}
	s.render(w, r, "acl-form", "Named ACL", "Edit an API-owned ACL.", "acl", "RESOLUTION / ACL / EDIT", d)
}

func (s *Server) aclAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/acl/"), "/")
	if len(parts) != 2 || !isResourceName(parts[0]) {
		http.NotFound(w, r)
		return
	}
	name, action := parts[0], parts[1]
	if action == "edit" && r.Method == http.MethodGet {
		s.aclForm(w, r, name)
		return
	}
	if action != "delete" {
		http.NotFound(w, r)
		return
	}
	d := PageData{Action: "acl", Form: map[string]string{"id": easydns.Escape(name), "name": name}}
	var policies easydns.Policies
	if e := s.get(r.Context(), "/api/v1/policies", &policies); e != nil {
		d.Error = e.Error()
	} else if !containsString(policies.APIManagedACLs, name) {
		d.Error = "Only API-managed ACLs can be deleted."
	}
	if r.Method == http.MethodPost && d.Error == "" {
		if r.FormValue("confirm") != name {
			d.Error = "Type the ACL name exactly to confirm."
		} else if e := s.api.Write(r.Context(), "DELETE", "/api/v1/policies/acls/"+easydns.Escape(name), nil, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/acl?notice=acl-deleted")
			return
		}
	}
	s.render(w, r, "overlay-confirm", "Delete ACL", "Delete an API-managed ACL.", "acl", "RESOLUTION / ACL / DELETE", d)
}

func (s *Server) viewForm(w http.ResponseWriter, r *http.Request, name string) {
	d := PageData{Action: "new", Form: map[string]string{"name": name, "forward_zones": "[]", "recursion": "inherit", "resolution": "inherit"}}
	if name != "" {
		d.Action = "edit"
		var p easydns.Policies
		if e := s.get(r.Context(), "/api/v1/policies", &p); e != nil {
			d.Error = e.Error()
		} else if !containsString(p.APIManagedViews, name) {
			d.Error = "View is file-configured or not found; only API-managed views can be edited."
		} else {
			for _, view := range p.Views {
				if fmt.Sprint(view["name"]) != name {
					continue
				}
				d.Form["clients"] = joinStrings(view["clients"])
				d.Form["upstreams"] = joinStrings(view["upstreams"])
				if v, ok := view["resolution"].(string); ok {
					d.Form["resolution"] = v
				}
				if v, ok := view["recursion"].(bool); ok {
					d.Form["recursion"] = fmt.Sprint(v)
				}
				if v, ok := view["forward_zones"]; ok {
					j, _ := json.MarshalIndent(v, "", "  ")
					d.Form["forward_zones"] = string(j)
				}
			}
		}
	}
	s.render(w, r, "view-form", "Split-horizon view", "Define view clients and resolution behaviour in the API overlay.", "views", "RESOLUTION / VIEWS / EDIT", d)
}

func (s *Server) viewSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	d := PageData{Action: "new", Form: formValues(r, "name", "clients", "upstreams", "resolution", "recursion", "forward_zones")}
	forward := make([]map[string]any, 0)
	if !isResourceName(name) {
		d.Error = "Invalid view name (max 63 characters, letters/digits/-/_ only)."
	}
	if d.Error == "" && len(splitLines(d.Form["clients"])) == 0 {
		d.Error = "A view must specify at least one client or ACL."
	}
	if d.Error == "" {
		text := strings.TrimSpace(d.Form["forward_zones"])
		if text != "" && json.Unmarshal([]byte(text), &forward) != nil {
			d.Error = "Forward zones must be a JSON array."
		}
	}
	if d.Error == "" {
		body := map[string]any{"name": name, "clients": splitLines(d.Form["clients"]), "upstreams": splitLines(d.Form["upstreams"]), "forward_zones": forward}
		if d.Form["recursion"] == "true" {
			body["recursion"] = true
		} else if d.Form["recursion"] == "false" {
			body["recursion"] = false
		}
		if res := d.Form["resolution"]; res != "inherit" && res != "" {
			body["resolution"] = res
		}
		if e := s.api.Write(r.Context(), "PUT", "/api/v1/policies/views/"+easydns.Escape(name), body, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/views?notice=view-saved")
			return
		}
	}
	s.render(w, r, "view-form", "Split-horizon view", "Edit an API-owned view.", "views", "RESOLUTION / VIEWS / EDIT", d)
}

func (s *Server) viewAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/views/"), "/")
	if len(parts) != 2 || !isResourceName(parts[0]) {
		http.NotFound(w, r)
		return
	}
	name, action := parts[0], parts[1]
	if action == "edit" && r.Method == http.MethodGet {
		s.viewForm(w, r, name)
		return
	}
	if action != "delete" {
		http.NotFound(w, r)
		return
	}
	d := PageData{Action: "view", Form: map[string]string{"id": easydns.Escape(name), "name": name}}
	var policies easydns.Policies
	if e := s.get(r.Context(), "/api/v1/policies", &policies); e != nil {
		d.Error = e.Error()
	} else if !containsString(policies.APIManagedViews, name) {
		d.Error = "Only API-managed views can be deleted."
	}
	if r.Method == http.MethodPost && d.Error == "" {
		if r.FormValue("confirm") != name {
			d.Error = "Type the view name exactly to confirm."
		} else if e := s.api.Write(r.Context(), "DELETE", "/api/v1/policies/views/"+easydns.Escape(name), nil, "", nil); e != nil {
			d.Error = e.Error()
		} else {
			redirect(w, r, "/views?notice=view-deleted")
			return
		}
	}
	s.render(w, r, "overlay-confirm", "Delete view", "Delete an API-managed split-horizon view.", "views", "RESOLUTION / VIEWS / DELETE", d)
}

func (s *Server) rateLimitForm(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: map[string]string{}}
	var p easydns.Policies
	if e := s.get(r.Context(), "/api/v1/policies", &p); e != nil {
		d.Error = e.Error()
	} else {
		j, _ := json.MarshalIndent(p.RateLimit, "", "  ")
		d.Form["json"] = string(j)
		d.Policies = p
	}
	s.render(w, r, "rate-form", "DNS rate limiting", "Review and edit the full DNS/RRL limits JSON object.", "rate", "RESOLUTION / RATE LIMITING / EDIT", d)
}

func (s *Server) rateLimitSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	d := PageData{Form: formValues(r, "json")}
	var full map[string]any
	if e := json.Unmarshal([]byte(d.Form["json"]), &full); e != nil || len(full) == 0 {
		d.Error = "Enter a complete JSON object containing DNS rate-limit settings."
	} else if e := s.api.Write(r.Context(), "PUT", "/api/v1/policies/rate-limit", full, "", nil); e != nil {
		d.Error = e.Error()
	} else {
		redirect(w, r, "/rate-limiting?notice=rate-saved")
		return
	}
	s.render(w, r, "rate-form", "DNS rate limiting", "Edit DNS rate-limit settings.", "rate", "RESOLUTION / RATE LIMITING / EDIT", d)
}

func (s *Server) rateLimitReset(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("confirm") != "RESET" {
		redirect(w, r, "/rate-limiting/edit")
		return
	}
	if e := s.api.Write(r.Context(), "DELETE", "/api/v1/policies/rate-limit", nil, "", nil); e != nil {
		s.render(w, r, "rate-form", "DNS rate limiting", "Restore file settings.", "rate", "RESOLUTION / RATE LIMITING", PageData{Error: e.Error()})
		return
	}
	redirect(w, r, "/rate-limiting?notice=rate-reset")
}
