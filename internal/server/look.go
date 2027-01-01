package server

import (
	"net/http"
)

const themeCookie = "easydns_ui_theme"

// theme is light unless this browser chose dark.
func theme(r *http.Request) string {
	if c, err := r.Cookie(themeCookie); err == nil && c.Value == "dark" {
		return "dark"
	}
	return "light"
}
func (s *Server) themeSave(w http.ResponseWriter, r *http.Request) {
	value := "light"
	if r.FormValue("theme") == "dark" {
		value = "dark"
	}
	http.SetCookie(w, &http.Cookie{Name: themeCookie, Value: value, Path: "/", HttpOnly: true, Secure: s.auth.secureCookies(r), SameSite: http.SameSiteLaxMode, MaxAge: 365 * 24 * 60 * 60})
	redirect(w, r, nodeSwitchDestination(r.FormValue("next")))
}

type NavLink struct{ Key, Name, URL string }
type NavSection struct {
	Name  string
	Links []NavLink
}

func (n NavSection) Has(active string) bool {
	for _, l := range n.Links {
		if l.Key == active {
			return true
		}
	}
	return false
}
func navigation(multi bool) []NavSection {
	system := []NavLink{{"status", "Server status", "/status"}, {"configuration", "Configuration", "/configuration"}}
	if multi {
		system = append([]NavLink{{"servers", "Servers", "/servers"}}, system...)
	}
	return []NavSection{
		{"Start", []NavLink{{"overview", "Start", "/"}}},
		{"Zones", []NavLink{{"zones", "Zones", "/zones"}, {"search", "Find records", "/records"}, {"replace", "Replace an address", "/records/replace"}, {"keys", "Keys", "/keys"}}},
		{"Resolver", []NavLink{{"upstreams", "Upstreams", "/upstreams"}, {"cache", "Cache", "/cache"}, {"query", "DNS lookup", "/query"}, {"exceptions", "DNSSEC exceptions", "/dnssec-exceptions"}}},
		{"Filtering", []NavLink{{"policies", "Policies", "/policies"}, {"blocklists", "Blocklists", "/blocklists"}, {"blocked", "Is it blocked?", "/blocked"}, {"views", "Views", "/views"}, {"acl", "ACL", "/acl"}, {"rate", "Rate limiting", "/rate-limiting"}}},
		{"Activity", []NavLink{{"metrics", "Metrics", "/metrics"}, {"activity", "Right now", "/activity"}, {"querylog", "Query log", "/query-log"}, {"audit", "Audit log", "/audit"}}},
		{"System", system},
	}
}
