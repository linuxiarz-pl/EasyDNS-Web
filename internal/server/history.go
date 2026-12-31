package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

const historyVersions = 200
const historyLines = 40

// DiffLine is one record that came or went.
type DiffLine struct {
	Sign, Text string
}

// ZoneVersion is the zone as it was after one change.
type ZoneVersion struct {
	easydns.ZoneChange
	Who     string
	Lines   []DiffLine
	More    int
	Current bool
}

// VersionRestore is what going back to a version would do to the zone now.
type VersionRestore struct {
	Serial  uint32
	Undone  int
	Lines   []DiffLine
	Partial bool
}

func recordLine(r easydns.Record, zone string) string {
	return fmt.Sprintf("%s %d %s %s", relativeName(r.Name, zone), r.TTL, r.Type, r.Data)
}

// diffLines puts the old and the new form of a record next to each other.
func diffLines(removed, added []easydns.Record, zone string) []DiffLine {
	type item struct {
		key  string
		line DiffLine
	}
	var all []item
	for _, side := range []struct {
		sign    string
		records []easydns.Record
	}{{"-", removed}, {"+", added}} {
		for _, r := range side.records {
			all = append(all, item{strings.ToLower(r.Name) + " " + r.Type, DiffLine{side.sign, recordLine(r, zone)}})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].key < all[j].key })
	lines := make([]DiffLine, len(all))
	for i := range all {
		lines[i] = all[i].line
	}
	return lines
}

var auditSerial = regexp.MustCompile(`serial (?:Some\()?(\d+)`)

// changedBy finds in the audit log what produced each serial.
func (s *Server) changedBy(ctx context.Context, zone string) map[string]string {
	var log struct {
		Items []easydns.AuditItem `json:"items"`
	}
	out := map[string]string{}
	if s.get(ctx, "/api/v1/audit?n=1000", &log) != nil {
		return out
	}
	names := map[string]string{"record-add": "record added", "record-update": "record changed", "record-delete": "record deleted", "records-batch": "saved together", "zone-replace": "edited as text", "zone-restore": "earlier version restored", "records-replace": "address replaced", "dns-update": "dynamic update"}
	for _, a := range log.Items {
		m := auditSerial.FindStringSubmatch(a.Detail)
		if m == nil || a.Result != "ok" || !strings.EqualFold(strings.TrimSuffix(a.Target, "."), strings.TrimSuffix(zone, ".")) {
			continue
		}
		what := names[a.Action]
		if what == "" {
			what = a.Action
		}
		if a.Actor != "" {
			what += " by " + a.Actor
		}
		out[m[1]] = what
	}
	return out
}

func (s *Server) readHistory(ctx context.Context, zone string) (easydns.ZoneHistory, error) {
	var h easydns.ZoneHistory
	err := s.get(ctx, fmt.Sprintf("/api/v1/zones/%s/history?limit=%d", easydns.Escape(zone), historyVersions), &h)
	var ae *easydns.Error
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		err = errors.New("This server does not keep a readable history of the zone. That needs EasyDNS 0.1.11 or newer.")
	}
	return h, err
}

func (s *Server) zoneHistory(ctx context.Context, d *PageData, zone string) {
	h, err := s.readHistory(ctx, zone)
	if err != nil {
		d.HistoryNote = err.Error()
		return
	}
	d.HistoryKept, d.HistoryTotal = h.Kept, h.Total
	if len(h.Items) == 0 {
		return
	}
	who := s.changedBy(ctx, zone)
	for _, c := range h.Items {
		v := ZoneVersion{ZoneChange: c, Who: who[strconv.FormatUint(uint64(c.Serial), 10)], Lines: diffLines(c.Removed, c.Added, zone)}
		v.Current = h.Serial != nil && c.Serial == *h.Serial
		shown := min(len(v.Lines), historyLines)
		v.More = c.RemovedTotal + c.AddedTotal - shown
		v.Lines = v.Lines[:shown]
		d.History = append(d.History, v)
	}
	d.HistoryOldest = h.Items[len(h.Items)-1].FromSerial
}

// restorePlan adds up everything that happened after a version.
func restorePlan(h easydns.ZoneHistory, serial uint32, zone string) (VersionRestore, bool) {
	plan := VersionRestore{Serial: serial}
	type state struct{ now, then *easydns.Record }
	seen := map[string]*state{}
	touch := func(r *easydns.Record, isNow bool) {
		key := strings.ToLower(r.Name) + " " + r.Type + " " + r.Data
		st := seen[key]
		if st == nil {
			st = &state{}
			if isNow {
				st.now = r
			}
			seen[key] = st
		}
		st.then = nil
		if !isNow {
			st.then = r
		}
	}
	found := false
	for i := range h.Items {
		c := &h.Items[i]
		if c.Serial == serial {
			found = i > 0
			break
		}
		plan.Undone++
		plan.Partial = plan.Partial || c.AddedTotal > len(c.Added) || c.RemovedTotal > len(c.Removed)
		for j := range c.Added {
			touch(&c.Added[j], true)
		}
		for j := range c.Removed {
			touch(&c.Removed[j], false)
		}
		if c.FromSerial == serial {
			found = true
			break
		}
	}
	var gone, back []easydns.Record
	for _, st := range seen {
		if st.now != nil && st.then != nil && st.now.TTL == st.then.TTL {
			continue
		}
		if st.now != nil {
			gone = append(gone, *st.now)
		}
		if st.then != nil {
			back = append(back, *st.then)
		}
	}
	for _, side := range [][]easydns.Record{gone, back} {
		sort.Slice(side, func(i, j int) bool { return recordLine(side[i], zone) < recordLine(side[j], zone) })
	}
	plan.Lines = diffLines(gone, back, zone)
	return plan, found
}

func (s *Server) zoneRestoreForm(w http.ResponseWriter, r *http.Request, zone, problem string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Error: problem}
	z, etag, err := s.readZone(r.Context(), zone)
	d.Zone, d.ETag = z, etag
	if d.Zone.Name == "" {
		d.Zone.Name = zone
	}
	serial, bad := strconv.ParseUint(r.FormValue("serial"), 10, 32)
	switch {
	case err != nil:
		d.Error = err.Error()
	case bad != nil:
		d.Error = "Choose a version in the zone history."
	case !z.IsPrimary():
		d.Error = "A secondary zone follows its primary. Restore the version there."
	default:
		h, err := s.readHistory(r.Context(), zone)
		if err != nil {
			d.Error = err.Error()
			break
		}
		if h.Serial == nil || etag != fmt.Sprintf(`"%d"`, *h.Serial) {
			d.Error = "The zone changed while this page was loading. Load it again."
			break
		}
		plan, ok := restorePlan(h, uint32(serial), zone)
		if !ok {
			d.Error = "This version is not kept any more."
			break
		}
		d.Restore = &plan
	}
	s.render(w, r, "restore-confirm", "Restore an earlier version", zone, "zones", "DNS / ZONES / RESTORE", d)
}

func (s *Server) zoneRestore(w http.ResponseWriter, r *http.Request, zone string) {
	serial, err := strconv.ParseUint(r.FormValue("serial"), 10, 32)
	etag := r.FormValue("etag")
	if err != nil || etag == "" {
		s.zoneRestoreForm(w, r, zone, "Nothing was changed: the version is missing.")
		return
	}
	err = s.api.Write(r.Context(), http.MethodPost, "/api/v1/zones/"+easydns.Escape(zone)+"/restore", map[string]any{"serial": serial}, etag, nil)
	if err != nil {
		reason := err.Error()
		var ae *easydns.Error
		if errors.As(err, &ae) && ae.Status == http.StatusPreconditionFailed {
			reason = "somebody else changed the zone in the meantime. The list below is up to date"
		}
		s.zoneRestoreForm(w, r, zone, "Nothing was changed: "+reason+".")
		return
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/history?notice=zone-restored")
}
