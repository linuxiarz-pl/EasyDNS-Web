package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// needs0112 explains a 404 of a server that does not have the endpoint yet.
func needs0112(err error, what string) string {
	var ae *easydns.Error
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return what + " needs EasyDNS 0.1.12 or newer on this server."
	}
	return err.Error()
}

// activityMinutes are the periods offered on the page.
var activityMinutes = []int{5, 15, 60}

// TopList is one ranking on the "Right now" page.
type TopList struct {
	Title, Column, Empty, Action string
	Rows                         []Counted
	Total                        uint64
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	d := PageData{Minutes: 15}
	if n, err := strconv.Atoi(r.URL.Query().Get("minutes")); err == nil {
		for _, m := range activityMinutes {
			if m == n {
				d.Minutes = n
			}
		}
	}
	if s.get(r.Context(), "/api/v1/status", &d.Status) == nil {
		d.Blocking = d.Status.Blocking
	}
	var top easydns.Top
	if err := s.get(r.Context(), fmt.Sprintf("/api/v1/stats/top?minutes=%d&limit=15", d.Minutes), &top); err != nil {
		d.ActivityNote = needs0112(err, "This page")
	} else if !top.Enabled {
		d.ActivityNote = "Counting is switched off on this server (logging.top_queries)."
	} else {
		d.Top = &top
		clients := make([]Counted, len(top.Clients))
		for i, c := range top.Clients {
			clients[i] = Counted{c.Client, c.Count}
		}
		names := func(v []easydns.TopName) []Counted {
			out := make([]Counted, len(v))
			for i, n := range v {
				out[i] = Counted{n.Name, n.Count}
			}
			return out
		}
		d.TopLists = []TopList{
			{Title: "Most asked", Column: "name", Empty: "Nobody has asked yet.", Action: "look", Rows: names(top.Names), Total: top.Queries},
			{Title: "Blocked", Column: "name", Empty: "Nothing was blocked.", Action: "allow", Rows: names(top.Blocked), Total: top.Queries},
			{Title: "Who asks", Column: "client", Empty: "Nobody has asked yet.", Rows: clients, Total: top.Queries},
			{Title: "Names that do not exist", Column: "name", Empty: "No NXDOMAIN answers.", Action: "look", Rows: names(top.NXDomain), Total: top.Queries},
			{Title: "Failed", Column: "name", Empty: "No SERVFAIL answers.", Action: "look", Rows: names(top.Failed), Total: top.Queries},
		}
	}
	s.render(w, r, "activity", "Right now", "What this server is asked. Refreshes by itself.", "activity", "ACTIVITY / RIGHT NOW", d)
}

// activityAllow puts a blocked name on the allowlist.
func (s *Server) activityAllow(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(strings.TrimSpace(r.FormValue("name")), ".")
	if name == "" || len(name) > 253 || strings.ContainsAny(name, " /\\\r\n") {
		http.Error(w, "Invalid name", http.StatusBadRequest)
		return
	}
	err := s.api.Write(r.Context(), "POST", "/api/v1/policies/allowlist", map[string]string{"domain": name}, "", nil)
	var ae *easydns.Error
	if err != nil && !(errors.As(err, &ae) && ae.Status == http.StatusConflict) { // already there
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if r.FormValue("next") == "/blocked" {
		q := url.Values{"notice": {"name-allowed"}, "name": {name}, "type": {r.FormValue("type")}, "client": {r.FormValue("client")}}
		redirect(w, r, "/blocked?"+q.Encode())
		return
	}
	redirect(w, r, "/activity?notice=name-allowed")
}

// pauseBlocking stops applying block lists for some minutes, or resumes with minutes=0.
func (s *Server) pauseBlocking(w http.ResponseWriter, r *http.Request) {
	minutes, err := strconv.Atoi(r.FormValue("minutes"))
	if err != nil || minutes < 0 || minutes > 1440 {
		http.Error(w, "Choose 1 to 1440 minutes", http.StatusBadRequest)
		return
	}
	notice := "blocking-paused"
	if minutes == 0 {
		notice = "blocking-resumed"
		err = s.api.Write(r.Context(), "DELETE", "/api/v1/policies/pause", nil, "", nil)
	} else {
		err = s.api.Write(r.Context(), "POST", "/api/v1/policies/pause", map[string]int{"minutes": minutes}, "", nil)
	}
	if err != nil {
		http.Error(w, needs0112(err, "Pausing"), http.StatusBadGateway)
		return
	}
	next := "/policies"
	if r.FormValue("next") == "/activity" || r.FormValue("next") == "/" {
		next = r.FormValue("next")
	}
	redirect(w, r, next+"?notice="+notice)
}

// Problem is one finding of a zone check in words.
type Problem struct{ Level, Name, Text, Hint string }

func problem(f easydns.Finding, zone string) Problem {
	p := Problem{Level: f.Level, Name: relativeName(f.Name, zone)}
	if p.Name == "@" {
		p.Name = "" // about the zone as a whole
	}
	// names without the final dot read better in a sentence
	d := strings.TrimSuffix(strings.NewReplacer(". ", " ", ".,", ",").Replace(f.Detail), ".")
	switch f.Code {
	case "target-missing":
		p.Text = d + " does not exist."
		p.Hint = "Add the target or remove this record."
	case "target-no-address":
		p.Text = d + " has no A or AAAA record."
		p.Hint = "Clients cannot reach it."
	case "target-is-cname":
		p.Text = d + " is a CNAME."
		p.Hint = "MX, NS and SRV must point to a name with an address (RFC 2181). Some mail servers refuse it."
	case "alias-unresolved":
		p.Text = "The ANAME target " + d + " has no address, or could not be looked up."
		p.Hint = "The last known addresses stay in use. The Records tab shows the reason."
	case "ttl-zero":
		p.Text = d + " has a TTL of 0, so nobody may cache it."
	case "ttl-differs":
		p.Text = "The " + d + " records have different TTLs."
		p.Hint = "Resolvers treat them as one set and use the lowest."
	case "soa-retry":
		p.Text = "SOA retry is not shorter than refresh (" + d + ")."
		p.Hint = "A secondary should try again sooner than its normal refresh."
	case "soa-expire":
		p.Text = "SOA expire is too short (" + d + ")."
		p.Hint = "Secondaries stop answering before they had a chance to try again."
	case "soa-negative":
		p.Text = "Missing names are cached for " + d + " seconds."
		p.Hint = "A new record may stay invisible for that long."
	case "spf-twice":
		p.Text = "There are " + d + " SPF records."
		p.Hint = "Receivers treat that as an error. Merge them into one."
	case "spf-missing":
		p.Text = "The zone takes mail but has no SPF record."
		p.Hint = "Others can send mail in its name more easily."
	case "dmarc-missing":
		p.Text = "The zone takes mail but has no DMARC record (_dmarc)."
		p.Hint = "Receivers get no instruction for forged mail."
	case "caa-missing":
		p.Text = "No CAA record."
		p.Hint = "Any certificate authority may issue certificates for this name."
	case "one-ns":
		p.Text = "Fewer than two name servers."
		p.Hint = "When it is down, the zone is gone."
	case "ns-no-address":
		p.Text = "Name server " + d + " has no address."
	case "ns-no-answer":
		p.Text = "Name server " + d + " does not answer."
	case "ns-not-authoritative":
		p.Text = "Name server " + d + " does not serve this zone."
	case "ns-other-serial":
		p.Text = "Another serial on " + d + "."
		p.Hint = "Normal for a moment after a change. If it stays, look at the transfers."
	case "not-delegated":
		p.Text = "The parent zone " + d + " does not delegate this name."
		p.Hint = "The world cannot find the zone. Set the name servers at the registrar."
	case "ns-not-in-parent":
		p.Text = "Not listed in the parent zone: " + d
		p.Hint = "Add it at the registrar, or remove the NS record here."
	case "ns-only-in-parent":
		p.Text = "Only in the parent zone: " + d
		p.Hint = "Remove it at the registrar, or add the NS record here."
	case "ds-but-unsigned":
		p.Text = "The parent zone has a DS record, but this zone is not signed."
		p.Hint = "Validating resolvers refuse every name in it. Remove DS at the registrar or sign the zone."
	case "ds-mismatch":
		p.Text = "DS in the parent zone fits none of the keys here."
		p.Hint = "Validating resolvers refuse every name in it. The right DS is on the DNSSEC tab."
	case "ds-missing":
		p.Text = "The zone is signed, but the parent zone has no DS record."
		p.Hint = "Signatures are not checked by anyone until it is there. It is on the DNSSEC tab."
	default:
		p.Text = strings.TrimSpace(f.Code + " " + d)
	}
	return p
}

func (s *Server) zoneCheck(ctx context.Context, d *PageData, zone string) {
	var c easydns.ZoneCheck
	if err := s.get(ctx, "/api/v1/zones/"+easydns.Escape(zone)+"/check", &c); err != nil {
		d.CheckNote = needs0112(err, "Checking a zone")
		return
	}
	d.Check = &c
	for _, f := range c.Findings {
		d.Problems = append(d.Problems, problem(f, zone))
	}
}

func (s *Server) recordSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	t := strings.TrimSpace(r.URL.Query().Get("type"))
	d := PageData{Filter: map[string]string{"q": q, "type": t}}
	if q != "" {
		var found easydns.Found
		v := url.Values{"q": {q}, "limit": {"200"}}
		if t != "" {
			v.Set("type", t)
		}
		if err := s.get(r.Context(), "/api/v1/records/search?"+v.Encode(), &found); err != nil {
			d.Error = needs0112(err, "Searching all zones")
		} else {
			d.Found = &found
			d.IsAddress = net.ParseIP(q) != nil
		}
	}
	s.render(w, r, "record-search", "Find records", "Looks in the names and values of all zones on this server.", "search", "ZONES / FIND RECORDS", d)
}

// recordReplace shows what would change (GET) or changes the zones that were ticked (POST).
func (s *Server) recordReplace(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: map[string]string{"from": strings.TrimSpace(r.FormValue("from")), "to": strings.TrimSpace(r.FormValue("to"))}}
	apply := r.Method == http.MethodPost
	body := map[string]any{"from": d.Form["from"], "to": d.Form["to"], "dry_run": !apply}
	if apply {
		zones := []map[string]any{}
		for _, z := range r.PostForm["zone"] {
			serial, name, _ := strings.Cut(z, " ")
			n, err := strconv.ParseUint(serial, 10, 32)
			if err != nil || name == "" {
				http.Error(w, "Invalid zone", http.StatusBadRequest)
				return
			}
			zones = append(zones, map[string]any{"name": name, "serial": n})
		}
		if len(zones) == 0 {
			d.Error = "Choose at least one zone."
			apply, body["dry_run"] = false, true
		} else {
			body["zones"] = zones
		}
	}
	if d.Form["from"] != "" && d.Form["to"] != "" {
		var res easydns.Replaced
		if err := s.api.Write(r.Context(), "POST", "/api/v1/records/replace", body, "", &res); err != nil {
			d.Error = needs0112(err, "Replacing in all zones")
		} else {
			d.Replaced = &res
		}
	} else if apply {
		d.Error = "Enter the old and the new value."
	}
	s.render(w, r, "record-replace", "Replace an address", "Puts a new address or host name in place of an old one, in all zones at once.", "replace", "ZONES / REPLACE", d)
}
