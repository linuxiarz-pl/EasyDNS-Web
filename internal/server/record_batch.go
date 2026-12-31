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

// recordBatch saves the collected changes: all of them as one new version of the
// zone, or none. Servers before 0.1.11 cannot do that, see recordsOneByOne.
func (s *Server) recordBatch(w http.ResponseWriter, r *http.Request, zone string) {
	var changes []RecordChange
	raw := r.FormValue("changes")
	if err := json.Unmarshal([]byte(raw), &changes); err != nil || len(changes) == 0 || len(changes) > maxBatch {
		s.zoneDetailWith(w, r, zone, "records", fmt.Sprintf("Nothing was saved. Send between 1 and %d changes at a time.", maxBatch), raw)
		return
	}
	for i := range changes {
		c := &changes[i]
		if err := c.check(); err != nil {
			s.zoneDetailWith(w, r, zone, "records", "Nothing was saved: "+err.Error()+".", raw)
			return
		}
		c.Name, c.Type, c.Data = strings.TrimSpace(c.Name), strings.ToUpper(strings.TrimSpace(c.Type)), recordData(c.Type, c.Data)
	}
	etag := r.FormValue("etag")
	if etag == "" {
		s.zoneDetailWith(w, r, zone, "records", "Nothing was saved: the zone serial is missing.", raw)
		return
	}
	err := s.api.Write(r.Context(), http.MethodPost, "/api/v1/zones/"+easydns.Escape(zone)+"/records/batch", map[string]any{"changes": changes}, etag, nil)
	var ae *easydns.Error
	if errors.As(err, &ae) && ae.Status == http.StatusMethodNotAllowed {
		s.recordsOneByOne(w, r, zone, etag, changes)
		return
	}
	if err != nil {
		s.zoneDetailWith(w, r, zone, "records", "Nothing was saved: "+saveProblem(err)+". The changes are still marked below.", raw)
		return
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/records?notice=records-saved")
}

// recordData prepares a value for saving. TXT text without quotes is one string.
// EasyDNS before 0.1.11 returned it without quotes and split it at the spaces,
// which turned "v=spf1 mx -all" into "v=spf1mx-all".
func recordData(rtype, data string) string {
	data = strings.TrimSpace(data)
	if !strings.EqualFold(strings.TrimSpace(rtype), "TXT") || data == "" || strings.Contains(data, `"`) {
		return data
	}
	var parts []string
	part := ""
	for _, r := range data {
		if len(part)+len(string(r)) > 255 {
			parts, part = append(parts, part), ""
		}
		part += string(r)
	}
	for i, p := range append(parts, part) {
		if i == 0 {
			data = `"` + p + `"`
		} else {
			data += ` "` + p + `"`
		}
	}
	return data
}

func saveProblem(err error) string {
	var ae *easydns.Error
	if errors.As(err, &ae) && ae.Status == http.StatusPreconditionFailed {
		return "somebody else changed the zone in the meantime"
	}
	return err.Error()
}

// recordsOneByOne is for servers without the batch call. Every write is guarded by the serial the previous
// one returned, so a change by somebody else stops the run at once. What was
// not saved goes back to the editor.
func (s *Server) recordsOneByOne(w http.ResponseWriter, r *http.Request, zone, etag string, changes []RecordChange) {
	// Deletions first, so a new CNAME can take the place of an old A record.
	rank := map[string]int{"delete": 0, "update": 1, "add": 2}
	sort.SliceStable(changes, func(i, j int) bool { return rank[changes[i].Op] < rank[changes[j].Op] })
	base := "/api/v1/zones/" + easydns.Escape(zone) + "/records"
	for i, c := range changes {
		method, path := http.MethodPost, base
		var body any = map[string]any{"name": c.Name, "type": c.Type, "ttl": c.TTL, "data": c.Data}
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
			s.zoneDetailWith(w, r, zone, "records", fmt.Sprintf("Saved %d of %d changes, then stopped: %s. The rest is still marked below.", i, len(changes), saveProblem(err)), string(left))
			return
		}
		etag = next
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/records?notice=records-saved")
}
