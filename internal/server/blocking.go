package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// blockTypes are the query types offered on "Is it blocked?".
var blockTypes = []string{"A", "AAAA", "HTTPS", "CNAME", "MX", "TXT", "NS", "PTR", "SRV", "SVCB", "ANY"}

// blocked says whether filtering stops a name for a client, and what stops it.
func (s *Server) blocked(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: map[string]string{"type": "A"}}
	for _, k := range []string{"name", "type", "client"} {
		if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
			d.Form[k] = v
		}
	}
	d.Form["type"] = strings.ToUpper(d.Form["type"])
	if d.Form["name"] != "" || d.Form["client"] != "" {
		client, err := netip.ParseAddr(d.Form["client"])
		switch {
		case d.Form["name"] == "" || len(d.Form["name"]) > 255:
			d.Error = "Enter a name."
		case err != nil || client.Zone() != "":
			d.Error = "Enter the address of one client, such as 192.0.2.10."
		default:
			q := url.Values{"name": {d.Form["name"]}, "type": {d.Form["type"]}, "client": {client.Unmap().String()}}
			var out easydns.Decision
			if err := s.get(r.Context(), "/api/v1/policies/effective?"+q.Encode(), &out); err != nil {
				d.Error = err.Error()
			} else {
				d.Decision = &out
			}
		}
	}
	s.render(w, r, "blocked", "Is it blocked?", "What filtering does with a name for one client, and which list or rule does it.", "blocked", "FILTERING / IS IT BLOCKED", d)
}

// ListCheck is the result of reading the stored copy of a block list.
type ListCheck struct {
	ID, Name, Problem                                          string
	Remote, Enabled                                            bool
	Blocked, Allowed, Parsed, Rejected, Unsupported, Duplicate int
	State                                                      map[string]any
	Next                                                       any
}

func (s *Server) sourceCheck(w http.ResponseWriter, r *http.Request, id string) {
	c := &ListCheck{ID: id, Name: id}
	d := PageData{ListCheck: c}
	var detail struct {
		Source map[string]any `json:"source"`
		State  map[string]any `json:"state"`
		Next   any            `json:"next_refresh"`
	}
	if err := s.get(r.Context(), "/api/v1/blocklists/"+id, &detail); err != nil {
		d.ListCheck, d.Error = nil, err.Error()
	} else {
		if name, _ := detail.Source["name"].(string); name != "" {
			c.Name = name
		}
		address, _ := detail.Source["url"].(string)
		c.Remote = address != ""
		c.Enabled, _ = detail.Source["enabled"].(bool)
		c.State, c.Next = detail.State, detail.Next
		err := s.api.Write(r.Context(), "POST", "/api/v1/blocklists/"+id+"/validate", nil, "", easydns.Stream(c.read))
		var ae *easydns.Error
		switch {
		case err == nil:
		case errors.As(err, &ae) && (ae.Status == http.StatusConflict || ae.Status == http.StatusUnprocessableEntity || ae.Status == http.StatusBadRequest):
			c.Problem = ae.Message
		default:
			d.ListCheck, d.Error = nil, err.Error()
		}
	}
	s.render(w, r, "source-check", "Check of "+c.Name, "The copy of the list this server has now, read again line by line.", "blocklists", "FILTERING / BLOCKLISTS / CHECK", d)
}

// read counts the answer of the check. The server sends every name of the list in
// it, so the names are passed over one by one instead of being kept.
func (c *ListCheck) read(r io.Reader) error {
	dec := json.NewDecoder(r)
	if err := openDelim(dec, '{'); err != nil {
		return err
	}
	seen := false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		if key != "stats" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return err
			}
			continue
		}
		seen = true
		if err := openDelim(dec, '{'); err != nil {
			return err
		}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			switch key {
			case "blocked":
				c.Blocked, err = countItems(dec)
			case "allowed":
				c.Allowed, err = countItems(dec)
			case "parsed":
				err = dec.Decode(&c.Parsed)
			case "rejected":
				err = dec.Decode(&c.Rejected)
			case "unsupported":
				err = dec.Decode(&c.Unsupported)
			case "duplicates":
				err = dec.Decode(&c.Duplicate)
			default:
				var skip json.RawMessage
				err = dec.Decode(&skip)
			}
			if err != nil {
				return err
			}
		}
		if _, err := dec.Token(); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil { // an answer cut short is not a result
		return err
	}
	if !seen {
		return errors.New("no statistics in the answer")
	}
	return nil
}

func openDelim(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err == nil && t != want {
		err = fmt.Errorf("expected %v", want)
	}
	return err
}

func countItems(dec *json.Decoder) (int, error) {
	if err := openDelim(dec, '['); err != nil {
		return 0, err
	}
	n := 0
	for ; dec.More(); n++ {
		var item string
		if err := dec.Decode(&item); err != nil {
			return n, err
		}
	}
	_, err := dec.Token()
	return n, err
}

var intervalText = regexp.MustCompile(`^(0|[0-9]{1,8} *[smhd])$`)

// listInterval changes how often lists without an interval of their own are downloaded.
func (s *Server) listInterval(w http.ResponseWriter, r *http.Request) {
	v := strings.ToLower(strings.TrimSpace(r.FormValue("update_interval")))
	if !intervalText.MatchString(v) {
		http.Error(w, "Write a number with s, m, h or d, such as 12h, or 0", http.StatusBadRequest)
		return
	}
	body := map[string]string{"update_interval": strings.ReplaceAll(v, " ", "")}
	if err := s.api.Write(r.Context(), "PUT", "/api/v1/policies", body, "", nil); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	redirect(w, r, "/blocklists?notice=interval-saved")
}

// everyText writes the server's "86400s" as "1d". Zero (never) is empty.
func everyText(v any) string {
	text, _ := v.(string)
	d, err := time.ParseDuration(text)
	if err != nil {
		return text
	}
	for _, u := range []struct {
		size time.Duration
		name string
	}{{24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}} {
		if d > 0 && d%u.size == 0 {
			return fmt.Sprintf("%d%s", d/u.size, u.name)
		}
	}
	if d == 0 {
		return ""
	}
	return text
}

// listKey is the identifier of a list in API addresses, empty when it cannot be used in one.
func listKey(list map[string]any) string {
	for _, k := range []string{"id", "name"} {
		if v, _ := list[k].(string); v != "" {
			if validSourceID(v) {
				return v
			}
			return ""
		}
	}
	return ""
}

var typeName = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,15}$`)

func listTypes(text string) ([]string, bool) {
	out := []string{}
	for _, t := range strings.FieldsFunc(strings.ToUpper(text), func(c rune) bool { return c == ',' || c == ' ' || c == '\n' || c == '\r' || c == '\t' }) {
		if !typeName.MatchString(t) || len(out) == 64 {
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}
