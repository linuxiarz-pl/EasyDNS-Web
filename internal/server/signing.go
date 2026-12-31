package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// needs0115 explains the 404 of a server that does not have these endpoints yet.
func needs0115(err error, what string) string {
	var ae *easydns.Error
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return what + " needs EasyDNS 0.1.15 or newer on this server."
	}
	if ae != nil && ae.Status >= 400 && ae.Status < 500 && ae.Message != "" {
		return strings.ToUpper(ae.Message[:1]) + ae.Message[1:] + "." // a reason, not a failure
	}
	return err.Error()
}

// ---- DNSSEC of a zone

func (s *Server) loadSigning(ctx context.Context, d *PageData, zone string) {
	var z easydns.ZoneDNSSEC
	if err := s.get(ctx, "/api/v1/zones/"+easydns.Escape(zone)+"/dnssec", &z); err != nil {
		d.SigningNote = needs0115(err, "Changing DNSSEC here")
		return
	}
	d.Signing = &z
	d.DNSSECInfo = z.Status
}

var signingAlgorithms = []string{"ecdsap256", "ed25519", "ecdsap384", "ed448"}

func (s *Server) signingSave(w http.ResponseWriter, r *http.Request, zone string) {
	fail := func(msg string) { s.zoneDetailWith(w, r, zone, "dnssec", msg, "") }
	body := map[string]any{}
	if v := r.FormValue("algorithm"); v != "" {
		if !slices.Contains(signingAlgorithms, v) {
			fail("Choose an algorithm from the list.")
			return
		}
		body["algorithm"] = v
	}
	if v := r.FormValue("denial"); v != "" {
		if v != "nsec" && v != "nsec3" {
			fail("Choose NSEC or NSEC3.")
			return
		}
		body["denial"] = v
	}
	if v := r.FormValue("keys"); v != "" {
		body["split_keys"] = v == "two"
	}
	for _, f := range []string{"zsk_lifetime_days", "ksk_lifetime_days"} {
		if v := strings.TrimSpace(r.FormValue(f)); v != "" {
			n, err := strconv.ParseUint(v, 10, 16)
			if err != nil {
				fail("The lifetime of a key is a number of days.")
				return
			}
			body[f] = n
		}
	}
	if r.Form.Has("parental_agents") {
		body["parental_agents"] = strings.Fields(strings.ReplaceAll(r.FormValue("parental_agents"), ",", " "))
	}
	if err := s.api.Write(r.Context(), "PUT", "/api/v1/zones/"+easydns.Escape(zone)+"/dnssec", body, "", nil); err != nil {
		fail(needs0115(err, "Changing DNSSEC here"))
		return
	}
	n := "dnssec-saved"
	if r.FormValue("first") == "yes" {
		n = "dnssec-on"
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/dnssec?notice="+n)
}

func (s *Server) signingSeen(w http.ResponseWriter, r *http.Request, zone string) {
	tag, err := strconv.ParseUint(r.FormValue("tag"), 10, 16)
	if err != nil {
		http.Error(w, "Invalid key tag", http.StatusBadRequest)
		return
	}
	var z easydns.ZoneDNSSEC
	if err := s.api.Write(r.Context(), "POST", "/api/v1/zones/"+easydns.Escape(zone)+"/dnssec/ds-seen", map[string]uint64{"tag": tag}, "", &z); err != nil {
		s.zoneDetailWith(w, r, zone, "dnssec", needs0115(err, "Confirming a DS record"), "")
		return
	}
	n := "ds-seen"
	if z.CheckedAtParent != nil && !*z.CheckedAtParent {
		n = "ds-believed"
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/dnssec?notice="+n)
}

// signingOff asks first (GET): a DS that is still in the parent zone, or in a cache, makes
// the unsigned zone invalid.
func (s *Server) signingOff(w http.ResponseWriter, r *http.Request, zone string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Form: map[string]string{"zone": strings.TrimSuffix(zone, ".")}}
	if r.Method == http.MethodPost {
		if r.FormValue("ds_removed") != "yes" {
			d.Error = "Tick the box when the DS record has been gone for a day."
		} else if err := s.api.Write(r.Context(), "DELETE", "/api/v1/zones/"+easydns.Escape(zone)+"/dnssec?ds_removed=true", nil, "", nil); err != nil {
			d.Error = needs0115(err, "Changing DNSSEC here")
		} else {
			redirect(w, r, d.ZoneURL+"/dnssec?notice=dnssec-off")
			return
		}
	}
	s.render(w, r, "dnssec-off", "Stop signing "+d.Form["zone"], "The order matters: first the registrar, then here.", "zones", "ZONES / DNSSEC / OFF", d)
}

// ---- update rules of a zone

func (s *Server) loadUpdates(ctx context.Context, d *PageData, zone string) {
	var u easydns.UpdateRules
	if err := s.get(ctx, "/api/v1/zones/"+easydns.Escape(zone)+"/update-rules", &u); err != nil {
		d.UpdatesNote = needs0115(err, "This page")
		return
	}
	d.Updates = &u
	var k easydns.TSIGKeys
	if err := s.get(ctx, "/api/v1/keys", &k); err == nil {
		d.Keys = k.Items
	}
}

var updateMatches = []string{"name", "subdomain", "wildcard", "zonesub"}
var recordTypeWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,15}$`)

// updateRule puts the fields of the form together to one rule in BIND syntax.
func updateRule(zone, key, match, name, types string) (string, error) {
	if key == "" || strings.ContainsAny(key, " \t\r\n;*") {
		return "", errors.New("Choose a key.")
	}
	if !slices.Contains(updateMatches, match) {
		return "", errors.New("Choose which names the key may change.")
	}
	words := []string{"grant", key, match}
	if match != "zonesub" {
		name = strings.TrimSpace(name)
		if name == "" || strings.ContainsAny(name, " \t\r\n;") {
			return "", errors.New("Enter one name, such as office.")
		}
		words = append(words, absoluteName(name, zone))
	}
	list := strings.Fields(strings.ReplaceAll(types, ",", " "))
	if len(list) == 0 {
		return "", errors.New("Enter the record types, such as A AAAA.")
	}
	for _, t := range list {
		if !recordTypeWord.MatchString(t) {
			return "", errors.New(t + " is not a record type.")
		}
		words = append(words, strings.ToUpper(t))
	}
	return strings.Join(words, " "), nil
}

// absoluteName completes a name the way a zone file does, but also takes one that was
// written out without the final dot.
func absoluteName(name, zone string) string {
	zone = strings.TrimSuffix(zone, ".")
	bare := strings.TrimSuffix(name, ".")
	if name == "@" || strings.EqualFold(bare, zone) {
		return zone + "."
	}
	if name != bare || strings.HasSuffix(strings.ToLower(bare), "."+strings.ToLower(zone)) {
		return bare + "."
	}
	return bare + "." + zone + "."
}

// updatesSave adds a rule or removes one. The API takes the whole list, so it is read again first.
func (s *Server) updatesSave(w http.ResponseWriter, r *http.Request, zone string) {
	path := "/api/v1/zones/" + easydns.Escape(zone) + "/update-rules"
	fail := func(msg string) { s.zoneDetailWith(w, r, zone, "updates", msg, "") }
	var u easydns.UpdateRules
	if err := s.get(r.Context(), path, &u); err != nil {
		fail(needs0115(err, "This page"))
		return
	}
	rules := []string{}
	for _, x := range u.Items {
		if x.Source == "api" {
			rules = append(rules, x.Text)
		}
	}
	n := "rule-key-added"
	if gone := r.FormValue("remove"); gone != "" {
		i := slices.Index(rules, gone)
		if i < 0 {
			fail("This rule does not exist any more.")
			return
		}
		rules = slices.Delete(rules, i, i+1)
		n = "rule-key-removed"
	} else {
		rule, err := updateRule(zone, r.FormValue("key"), r.FormValue("match"), r.FormValue("name"), r.FormValue("types"))
		if err != nil {
			fail(err.Error())
			return
		}
		if !slices.Contains(rules, rule) {
			rules = append(rules, rule)
		}
	}
	if err := s.api.Write(r.Context(), "PUT", path, map[string]any{"rules": rules}, "", nil); err != nil {
		fail(needs0115(err, "This page"))
		return
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/updates?notice="+n)
}

// ---- TSIG keys

var keyAlgorithms = []string{"hmac-sha256", "hmac-sha384", "hmac-sha512", "hmac-md5"}

func (s *Server) keysPage(w http.ResponseWriter, r *http.Request, d PageData) {
	var k easydns.TSIGKeys
	if err := s.get(r.Context(), "/api/v1/keys", &k); err != nil {
		d.KeysNote = needs0115(err, "This page")
	} else {
		d.Keys = k.Items
	}
	if d.Form == nil {
		d.Form = map[string]string{}
	}
	s.render(w, r, "keys", "Keys", "TSIG keys sign zone transfers and dynamic updates.", "keys", "ZONES / KEYS", d)
}

func (s *Server) keyCreate(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: formValues(r, "name", "algorithm")}
	name := strings.TrimSpace(d.Form["name"])
	if name == "" || !slices.Contains(keyAlgorithms, d.Form["algorithm"]) {
		d.Error = "Enter a name and choose an algorithm."
		s.keysPage(w, r, d)
		return
	}
	body := map[string]any{"name": name, "algorithm": d.Form["algorithm"], "allow_md5": d.Form["algorithm"] == "hmac-md5"}
	s.showSecret(w, r, d, "POST", "/api/v1/keys", body, "created")
}

// showSecret makes a secret and shows it in this answer. It is never put into an address,
// a cookie or the panel's own storage, so it cannot be shown again.
func (s *Server) showSecret(w http.ResponseWriter, r *http.Request, d PageData, method, path string, body any, what string) {
	var k easydns.TSIGKey
	if err := s.api.Write(r.Context(), method, path, body, "", &k); err != nil {
		d.Error = needs0115(err, "This page")
	} else {
		d.NewKey = &k
		d.Action = what
		d.Form = nil
	}
	s.keysPage(w, r, d)
}

// keyAction renews or deletes a key; GET asks first.
func (s *Server) keyAction(w http.ResponseWriter, r *http.Request, action string) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || len(name) > 255 {
		http.Error(w, "Invalid key name", http.StatusBadRequest)
		return
	}
	d := PageData{Action: action, Form: map[string]string{"name": name}}
	path := "/api/v1/keys/" + easydns.Escape(name)
	if r.Method == http.MethodPost && action == "rotate" {
		s.showSecret(w, r, PageData{}, "POST", path+"/rotate", nil, "renewed")
		return
	}
	if r.Method == http.MethodPost {
		if err := s.api.Write(r.Context(), "DELETE", path, nil, "", nil); err != nil {
			d.Error = needs0115(err, "This page")
		} else {
			redirect(w, r, "/keys?notice=key-deleted")
			return
		}
	}
	var k easydns.TSIGKeys
	if err := s.get(r.Context(), "/api/v1/keys", &k); err == nil {
		i := slices.IndexFunc(k.Items, func(k easydns.TSIGKey) bool { return strings.EqualFold(k.Name, name) })
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		d.Keys = k.Items[i : i+1]
	} else if d.Error == "" {
		d.Error = needs0115(err, "This page")
	}
	title := "Delete the key " + name
	if action == "rotate" {
		title = "New secret for " + name
	}
	s.render(w, r, "key-confirm", title, "", "keys", "ZONES / KEYS", d)
}

// ---- domains whose DNSSEC is not checked

func (s *Server) exceptionsPage(w http.ResponseWriter, r *http.Request, d PageData) {
	var u easydns.UncheckedDomains
	if err := s.get(r.Context(), "/api/v1/dnssec/negative-trust-anchors", &u); err != nil {
		d.ExceptionsNote = needs0115(err, "This page")
	} else {
		d.Exceptions = &u
	}
	if d.Form == nil {
		d.Form = map[string]string{"domain": strings.TrimSpace(r.URL.Query().Get("domain")), "minutes": "1440"}
	}
	s.render(w, r, "exceptions", "DNSSEC exceptions", "Domains whose signatures the resolver does not check.", "exceptions", "RESOLVER / DNSSEC EXCEPTIONS", d)
}

var exceptionMinutes = []int{60, 1440, 10080, 43200, 0}

func (s *Server) exceptionSave(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: formValues(r, "domain", "minutes", "reason")}
	domain := strings.TrimSuffix(strings.TrimSpace(d.Form["domain"]), ".")
	minutes, err := strconv.Atoi(d.Form["minutes"])
	if domain == "" || len(domain) > 253 || strings.ContainsAny(domain, " /\\\r\n\t") {
		d.Error = "Enter one domain, such as example.com."
	} else if err != nil || !slices.Contains(exceptionMinutes, minutes) {
		d.Error = "Choose for how long."
	} else {
		body := map[string]any{"minutes": minutes, "reason": strings.TrimSpace(d.Form["reason"])}
		if err := s.api.Write(r.Context(), "PUT", "/api/v1/dnssec/negative-trust-anchors/"+url.PathEscape(domain), body, "", nil); err != nil {
			d.Error = needs0115(err, "This page")
		} else {
			redirect(w, r, "/dnssec-exceptions?notice=exception-added")
			return
		}
	}
	s.exceptionsPage(w, r, d)
}

func (s *Server) exceptionRemove(w http.ResponseWriter, r *http.Request) {
	domain := strings.TrimSuffix(strings.TrimSpace(r.FormValue("domain")), ".")
	if domain == "" || strings.ContainsAny(domain, "/\\") {
		http.Error(w, "Invalid domain", http.StatusBadRequest)
		return
	}
	if err := s.api.Write(r.Context(), "DELETE", "/api/v1/dnssec/negative-trust-anchors/"+url.PathEscape(domain), nil, "", nil); err != nil {
		s.exceptionsPage(w, r, PageData{Error: needs0115(err, "This page")})
		return
	}
	redirect(w, r, "/dnssec-exceptions?notice=exception-removed")
}
