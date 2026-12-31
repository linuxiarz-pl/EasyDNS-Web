package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

const maxBatch = 100

// RecordChange is one unsaved line from the zone editor. ID is empty for a new
// record; Name, Type, TTL and Data are ignored for a deletion.
type RecordChange struct {
	Op   string `json:"op"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Type string `json:"type"`
	TTL  uint32 `json:"ttl"`
	Data string `json:"data"`
}

func (c RecordChange) check() error {
	switch c.Op {
	case "delete", "update":
		if c.ID == "" {
			return errors.New("a change has no record id")
		}
	case "add":
	default:
		return errors.New("unknown change")
	}
	if c.Op != "delete" && (strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Type) == "" || strings.TrimSpace(c.Data) == "") {
		return errors.New("name, type and value are required")
	}
	if strings.EqualFold(c.Type, "SOA") {
		return errors.New("the SOA record is changed by editing the zone as text")
	}
	return nil
}

// recordBatch saves the collected changes one by one, because EasyDNS has no
// call for several records. Every write is guarded by the serial the previous
// one returned, so a change by somebody else stops the run at once. What was
// not saved goes back to the editor.
func (s *Server) recordBatch(w http.ResponseWriter, r *http.Request, zone string) {
	var changes []RecordChange
	raw := r.FormValue("changes")
	if err := json.Unmarshal([]byte(raw), &changes); err != nil || len(changes) == 0 || len(changes) > maxBatch {
		s.zoneDetailWith(w, r, zone, "records", fmt.Sprintf("Nothing was saved. Send between 1 and %d changes at a time.", maxBatch), raw)
		return
	}
	for _, c := range changes {
		if err := c.check(); err != nil {
			s.zoneDetailWith(w, r, zone, "records", "Nothing was saved: "+err.Error()+".", raw)
			return
		}
	}
	etag := r.FormValue("etag")
	if etag == "" {
		s.zoneDetailWith(w, r, zone, "records", "Nothing was saved: the zone serial is missing.", raw)
		return
	}
	// Deletions first, so a new CNAME can take the place of an old A record.
	rank := map[string]int{"delete": 0, "update": 1, "add": 2}
	sort.SliceStable(changes, func(i, j int) bool { return rank[changes[i].Op] < rank[changes[j].Op] })
	base := "/api/v1/zones/" + easydns.Escape(zone) + "/records"
	for i, c := range changes {
		method, path := http.MethodPost, base
		var body any = map[string]any{"name": strings.TrimSpace(c.Name), "type": strings.ToUpper(strings.TrimSpace(c.Type)), "ttl": c.TTL, "data": strings.TrimSpace(c.Data)}
		if c.Op != "add" {
			path += "/" + easydns.Escape(c.ID)
			method = http.MethodPut
		}
		if c.Op == "delete" {
			method, body = http.MethodDelete, nil
		}
		var out any
		next, err := s.api.Do(r.Context(), method, path, body, etag, &out)
		if err == nil && next == "" && i+1 < len(changes) {
			err = errors.New("EasyDNS did not return the new serial, so the next change could not be protected")
			i++
		}
		if err != nil {
			left, _ := json.Marshal(changes[i:])
			reason := err.Error()
			var ae *easydns.Error
			if errors.As(err, &ae) && ae.Status == http.StatusPreconditionFailed {
				reason = "somebody else changed the zone in the meantime"
			}
			s.zoneDetailWith(w, r, zone, "records", fmt.Sprintf("Saved %d of %d changes, then stopped: %s. The rest is still marked below.", i, len(changes), reason), string(left))
			return
		}
		etag = next
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/records?notice=records-saved")
}
