package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/multiserver"
)

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	var d PageData
	errs := []string{}
	if e := s.get(r.Context(), "/api/v1/status", &d.Status); e != nil {
		errs = append(errs, callError(e))
	}
	if e := s.get(r.Context(), "/api/v1/stats", &d.Stats); e != nil {
		errs = append(errs, callError(e))
	}
	if e := s.get(r.Context(), "/api/v1/health", &d.Health); e != nil {
		errs = append(errs, callError(e))
	}
	var audits struct {
		Items []easydns.AuditItem `json:"items"`
	}
	if s.get(r.Context(), "/api/v1/audit?n=6", &audits) == nil {
		d.Audit = audits.Items
	}
	if s.historyDB != nil {
		key := multiserver.StorageID(s.selectedNode)
		archived := s.archiveAudit(key, audits.Items) == nil
		if saved, e := s.storedAudit(key, 6); e == nil && archived {
			d.Audit = saved
		}
	}
	newest, count, e, last := s.telemetry.Status()
	if newest != nil {
		d.RecentQueryRate = newest.QueryRate
	}
	var groups struct {
		Items []easydns.UpstreamGroup `json:"items"`
	}
	if s.get(r.Context(), "/api/v1/upstreams", &groups) == nil {
		d.Upstreams = groups.Items
	}
	d.SamplingCount = count
	d.SamplingTime = last.Local()
	d.SamplingError = e
	if len(errs) > 0 {
		d.Error = strings.Join(errs, "; ")
	}
	d.Blocking = d.Status.Blocking
	s.startPage(r.Context(), &d)
	s.render(w, r, "overview", "Overview", "DNS health, authority and resolver operations.", "overview", "DNS  /  OVERVIEW", d)
}
func (s *Server) zones(w http.ResponseWriter, r *http.Request) {
	var d PageData
	v := r.URL.Query()
	d.Filter = map[string]string{"name": v.Get("name"), "kind": v.Get("kind")}
	page := getInt(v.Get("page"), 1, 1, 100000)
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"25"}}
	for _, k := range []string{"name", "kind"} {
		if t := strings.TrimSpace(d.Filter[k]); t != "" {
			query.Set(k, t)
		}
	}
	var result easydns.Page[easydns.Zone]
	if err := s.get(r.Context(), "/api/v1/zones?"+query.Encode(), &result); err != nil {
		d.Error = err.Error()
	} else {
		d.Zones = result.Items
		d.Pagination = result.Pagination
	}
	s.render(w, r, "zones", "Zones", "Inspect authoritative and secondary zones and their state.", "zones", "DNS  /  ZONES", d)
}
func (s *Server) zoneCreateForm(w http.ResponseWriter, r *http.Request, fromFile bool) {
	d := PageData{Form: map[string]string{}, Action: "new"}
	if fromFile {
		d.Action = "import"
	}
	s.render(w, r, "zone-form", "Create primary zone", "Define a new primary zone on EasyDNS.", "zones", "DNS  /  ZONES  /  CREATE", d)
}
func (s *Server) zoneSecondaryForm(w http.ResponseWriter, r *http.Request) {
	d := PageData{Form: map[string]string{}, Action: "secondary"}
	s.render(w, r, "zone-form", "Create secondary zone", "Configure the primary DNS endpoints to enable AXFR/IXFR.", "zones", "DNS / ZONES / SECONDARY", d)
}
func (s *Server) zoneCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	d := PageData{Form: formValues(r, "name", "ns", "hostmaster", "transfer_acl", "notify", "zone_file", "mode", "primaries", "allow_notify", "transfer_client_tsig_key")}
	name := strings.TrimSpace(d.Form["name"])
	isFile := d.Form["mode"] == "import"
	isSecondary := d.Form["mode"] == "secondary"
	d.Action = "new"
	if isFile {
		d.Action = "import"
	} else if isSecondary {
		d.Action = "secondary"
	}
	if name == "" {
		d.Error = "Zone name is required."
		s.render(w, r, "zone-form", "Create primary zone", "Define a new primary zone.", "zones", "DNS / ZONES / CREATE", d)
		return
	}
	payload := map[string]any{"name": name, "transfer_acl": splitLines(d.Form["transfer_acl"]), "notify": splitLines(d.Form["notify"])}
	if isSecondary {
		primaries := splitLines(d.Form["primaries"])
		if len(primaries) == 0 {
			d.Error = "At least one primary DNS address (IP:port) is required."
		} else {
			payload["kind"] = "secondary"
			payload["primaries"] = primaries
			payload["allow_notify"] = splitLines(d.Form["allow_notify"])
			if key := strings.TrimSpace(d.Form["transfer_client_tsig_key"]); key != "" {
				payload["transfer"] = map[string]string{"tsig_key": key}
			}
		}
	} else if isFile {
		if strings.TrimSpace(d.Form["zone_file"]) == "" {
			d.Error = "Full zone file text is required."
		} else {
			payload["zone_file"] = d.Form["zone_file"]
		}
	} else {
		ns := splitLines(d.Form["ns"])
		if len(ns) == 0 {
			d.Error = "At least one nameserver is required."
		} else {
			payload["ns"] = ns
		}
		if strings.TrimSpace(d.Form["hostmaster"]) != "" {
			payload["hostmaster"] = strings.TrimSpace(d.Form["hostmaster"])
		}
	}
	if d.Error != "" {
		s.render(w, r, "zone-form", "Create primary zone", "Define a new primary zone.", "zones", "DNS / ZONES / CREATE", d)
		return
	}
	var res struct {
		Name string `json:"name"`
	}
	if err := s.api.Write(r.Context(), "POST", "/api/v1/zones", payload, "", &res); err != nil {
		d.Error = err.Error()
		s.render(w, r, "zone-form", "Create primary zone", "Define a new primary zone.", "zones", "DNS / ZONES / CREATE", d)
		return
	}
	if res.Name == "" {
		res.Name = name
	}
	redirect(w, r, "/zones/"+easydns.Escape(res.Name)+"?notice=zone-created")
}
func splitLines(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
	a := []string{}
	for _, x := range f {
		if x = strings.TrimSpace(x); x != "" {
			a = append(a, x)
		}
	}
	return a
}
func (s *Server) zoneRouter(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/zones/")
	p := strings.Split(path, "/")
	if len(p) == 0 || p[0] == "" {
		http.NotFound(w, r)
		return
	}
	zone, e := url.PathUnescape(p[0])
	if e != nil || strings.ContainsAny(zone, "/\\\x00") || len(zone) > 255 || strings.Trim(zone, ". ") == "" {
		http.Error(w, "Invalid zone name", 400)
		return
	}
	rest := p[1:]
	key := strings.Join(rest, "/")
	switch {
	case key == "" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "overview")
	case key == "records" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "records")
	case key == "records" && r.Method == "POST":
		s.recordSave(w, r, zone, "")
	case key == "records/batch" && r.Method == "POST":
		s.recordBatch(w, r, zone)
	case key == "records/new" && r.Method == "GET":
		s.recordForm(w, r, zone, "")
	case key == "transfers" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "transfers")
	case key == "history" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "history")
	case key == "check" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "check")
	case key == "restore" && r.Method == "GET":
		s.zoneRestoreForm(w, r, zone, "")
	case key == "restore" && r.Method == "POST":
		s.zoneRestore(w, r, zone)
	case key == "dnssec" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "dnssec")
	case key == "dnssec" && r.Method == "POST":
		s.signingSave(w, r, zone)
	case key == "dnssec/ds-seen" && r.Method == "POST":
		s.signingSeen(w, r, zone)
	case key == "dnssec/off" && (r.Method == "GET" || r.Method == "POST"):
		s.signingOff(w, r, zone)
	case key == "updates" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "updates")
	case key == "updates" && r.Method == "POST":
		s.updatesSave(w, r, zone)
	case key == "operations" && r.Method == "GET":
		s.zoneDetail(w, r, zone, "operations")
	case key == "settings" && r.Method == "GET":
		s.zoneSettingsForm(w, r, zone)
	case key == "settings" && r.Method == "POST":
		s.zoneSettingsSave(w, r, zone)
	case key == "export" && r.Method == "GET":
		s.zoneExport(w, r, zone)
	case key == "replace" && r.Method == "GET":
		s.zoneReplaceForm(w, r, zone)
	case key == "replace" && r.Method == "POST":
		s.zoneReplace(w, r, zone)
	case key == "delete" && r.Method == "GET":
		s.zoneDeleteForm(w, r, zone)
	case key == "delete" && r.Method == "POST":
		s.zoneDelete(w, r, zone)
	case key == "notify" && r.Method == "POST":
		s.zoneAction(w, r, zone, "notify")
	case key == "sync" && r.Method == "POST":
		s.zoneAction(w, r, zone, "sync")
	case len(rest) == 3 && rest[0] == "records" && rest[2] == "edit" && r.Method == "GET":
		s.recordForm(w, r, zone, rest[1])
	case len(rest) == 3 && rest[0] == "records" && rest[2] == "delete" && r.Method == "GET":
		s.recordDeleteForm(w, r, zone, rest[1])
	case len(rest) == 3 && rest[0] == "records" && rest[2] == "delete" && r.Method == "POST":
		s.recordDelete(w, r, zone, rest[1])
	case len(rest) == 2 && rest[0] == "records" && r.Method == "POST":
		s.recordSave(w, r, zone, rest[1])
	default:
		http.NotFound(w, r)
	}
}
func (s *Server) readZone(ctx context.Context, zone string) (easydns.Zone, string, error) {
	var out easydns.Zone
	etag, err := s.api.Get(ctx, "/api/v1/zones/"+easydns.Escape(zone), &out)
	return out, etag, err
}
func (s *Server) zoneDetail(w http.ResponseWriter, r *http.Request, name, tab string) {
	s.zoneDetailWith(w, r, name, tab, "", "")
}

// zoneDetailWith can also show a failed save, with the unsaved changes kept.
func (s *Server) zoneDetailWith(w http.ResponseWriter, r *http.Request, name, tab, problem, pending string) {
	d := PageData{Tab: tab, Error: problem, Pending: pending, ZoneURL: "/zones/" + easydns.Escape(name)}
	zone, etag, err := s.readZone(r.Context(), name)
	if err != nil {
		d.Error = err.Error()
	} else {
		d.Zone = zone
		d.ETag = etag
		d.IsPrimary = zone.IsPrimary()
		if tab == "dnssec" {
			var parseError error
			d.DNSSECInfo, parseError = easydns.ParseDNSSEC(zone.DNSSEC)
			if parseError != nil {
				d.Error = parseError.Error()
			}
			s.loadSigning(r.Context(), &d, name)
		}
	}
	if tab == "updates" && err == nil {
		s.loadUpdates(r.Context(), &d, name)
		d.Form = formValues(r, "key", "match", "name", "types")
	}
	if tab == "records" {
		v := r.URL.Query()
		page := getInt(v.Get("page"), 1, 1, 100000)
		d.HideDNSSEC = v.Get("hide_dnssec") == "1"
		d.Filter = map[string]string{"name": v.Get("name"), "type": v.Get("type")}
		query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"50"}}
		for _, key := range []string{"name", "type"} {
			if filter := strings.TrimSpace(d.Filter[key]); filter != "" {
				query.Set(key, filter)
			}
		}
		d.Pagination = easydns.Pagination{Page: page, PerPage: zoneRecordPageSize}
		if d.HideDNSSEC {
			cursor := parseRecordCursor(v.Get("cursor"))
			// A type included by the user but excluded by the checkbox
			// yields no visible rows. Still fetch the API metadata so the
			// total count is not misleadingly reported as zero.
			if isDNSSECRecordType(v.Get("type")) {
				var meta easydns.Page[easydns.Record]
				q := url.Values{"per_page": {"1"}, "page": {"1"}}
				if text := strings.TrimSpace(v.Get("name")); text != "" {
					q.Set("name", text)
				}
				q.Set("type", strings.TrimSpace(v.Get("type")))
				if _, er := s.api.Get(r.Context(), "/api/v1/zones/"+easydns.Escape(name)+"/records?"+q.Encode(), &meta); er != nil {
					if d.Error == "" {
						d.Error = er.Error()
					}
				} else {
					d.Pagination.Total = meta.Pagination.Total
				}
			} else {
				listed, er := s.listVisibleZoneRecords(r.Context(), name, query, cursor, page)
				if er != nil {
					if d.Error == "" {
						d.Error = er.Error()
					}
				} else {
					d.Records, d.Pagination.Total = listed.records, listed.rawTotal
					if listed.etag != "" {
						d.ETag = listed.etag
					}
					if listed.hasNext {
						d.RecordsNextURL = recordPageURL(name, v, page+1, listed.nextCursor, true)
					}
					if listed.hasPrev {
						d.RecordsPrevURL = recordPageURL(name, v, page-1, listed.prevCursor, true)
					}
				}
			}
		} else {
			var p easydns.Page[easydns.Record]
			if e, er := s.api.Get(r.Context(), "/api/v1/zones/"+easydns.Escape(name)+"/records?"+query.Encode(), &p); er != nil {
				if d.Error == "" {
					d.Error = er.Error()
				}
			} else {
				d.Records, d.Pagination = p.Items, p.Pagination
				if e != "" {
					d.ETag = e
				}
				if page > 1 {
					d.RecordsPrevURL = recordPageURL(name, v, page-1, 0, false)
				}
				if page*p.Pagination.PerPage < p.Pagination.Total {
					d.RecordsNextURL = recordPageURL(name, v, page+1, 0, false)
				}
			}
		}
	}
	if tab == "check" && err == nil {
		s.zoneCheck(r.Context(), &d, name)
	}
	if tab == "history" && err == nil {
		s.zoneHistory(r.Context(), &d, name)
	}
	if tab == "transfers" {
		d.TransferPage = getInt(r.URL.Query().Get("page"), 1, 1, 100000)
		d.TransferRetentionDays = s.retentionDays
		var a struct {
			Items []easydns.Transfer `json:"items"`
		}
		err := s.get(r.Context(), "/api/v1/zones/"+easydns.Escape(name)+"/transfers", &a)
		if err != nil && d.Error == "" {
			d.Error = err.Error() + "; archived events remain available"
		}
		d.Transfers = a.Items
		if s.historyDB != nil {
			key := multiserver.StorageID(s.selectedNode)
			archived := err != nil // read saved history when the live API is unavailable
			if err == nil {
				if e := s.archiveTransfers(key, name, a.Items); e != nil {
					if d.Error == "" {
						d.Error = "History archive write failed: " + e.Error()
					}
				} else {
					archived = true
				}
			}
			stored, e := s.storedTransfers(key, name)
			if e != nil {
				if d.Error == "" {
					d.Error = "History archive read failed: " + e.Error()
				}
			} else if archived {
				d.Transfers = stored
			}
		}
		// Bound each rendered page instead of returning 30 days of HTML rows.
		d.TransferCount = len(d.Transfers)
		const pageSize = 50
		d.TransferPages = (d.TransferCount + pageSize - 1) / pageSize
		if d.TransferPages == 0 {
			d.TransferPages = 1
		}
		if d.TransferPage > d.TransferPages {
			d.TransferPage = d.TransferPages
		}
		start := (d.TransferPage - 1) * pageSize
		end := start + pageSize
		if end > len(d.Transfers) {
			end = len(d.Transfers)
		}
		d.Transfers = d.Transfers[start:end]
	}
	if err == nil {
		d.Route = s.zoneRoute(r.Context(), zone)
	}
	s.render(w, r, "zone", "Zone · "+name, "Zone state, records, transfers and diagnostics.", "zones", "DNS  /  ZONES  /  "+name, d)
}
func (s *Server) findRecord(ctx context.Context, zone, id string, pageHint int) (easydns.Record, string, error) {
	// New API: direct lookup. Fall back to the paginated list for an older
	// EasyDNS server that predates GET /records/{id}.
	var one easydns.Record
	tag, directErr := s.api.Get(ctx, "/api/v1/zones/"+easydns.Escape(zone)+"/records/"+easydns.Escape(id), &one)
	if directErr == nil {
		return one, tag, nil
	}
	if ae, ok := directErr.(*easydns.Error); !ok || (ae.Status != 404 && ae.Status != 405) {
		return easydns.Record{}, "", directErr
	}
	// Legacy read: locate a record by ID in the real paginated record list.
	page := pageHint
	if page < 1 {
		page = 1
	}
	for n := 0; n < 100; n++ {
		var records easydns.Page[easydns.Record]
		path := fmt.Sprintf("/api/v1/zones/%s/records?page=%d&per_page=1000", easydns.Escape(zone), page)
		etag, err := s.api.Get(ctx, path, &records)
		if err != nil {
			return easydns.Record{}, "", err
		}
		for _, rec := range records.Items {
			if rec.ID == id {
				return rec, etag, nil
			}
		}
		if page*1000 >= records.Pagination.Total {
			break
		}
		page++
	}
	return easydns.Record{}, "", &easydns.Error{Status: 404, Message: "record not found in zone record listing"}
}
func (s *Server) recordForm(w http.ResponseWriter, r *http.Request, zone, id string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Form: map[string]string{"ttl": "3600"}, Action: "new"}
	z, _, err := s.readZone(r.Context(), zone)
	if err != nil {
		d.Error = err.Error()
	} else {
		d.Zone = z
		d.IsPrimary = z.IsPrimary()
	}
	if id != "" {
		d.Action = "edit"
		rec, etag, err := s.findRecord(r.Context(), zone, id, getInt(r.URL.Query().Get("page"), 1, 1, 100000))
		if err != nil {
			d.Error = err.Error()
		} else {
			d.Record = rec
			d.ETag = etag
			d.Form = map[string]string{"name": rec.Name, "type": rec.Type, "ttl": strconv.FormatUint(uint64(rec.TTL), 10), "data": rec.Data}
		}
	} else {
		var p easydns.Page[easydns.Record]
		etag, err := s.api.Get(r.Context(), "/api/v1/zones/"+easydns.Escape(zone)+"/records?per_page=1", &p)
		if err != nil {
			d.Error = err.Error()
		} else {
			d.ETag = etag
		}
	}
	s.render(w, r, "record-form", map[bool]string{true: "Edit DNS record", false: "Add DNS record"}[id != ""], "Modify an authoritative zone with serial conflict protection.", "zones", "DNS / ZONES / "+zone+" / RECORDS", d)
}
func (s *Server) recordSave(w http.ResponseWriter, r *http.Request, zone, id string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Action: "new", Form: formValues(r, "name", "type", "ttl", "data"), ETag: r.FormValue("etag")}
	if id != "" {
		d.Action = "edit"
		d.Record.ID = id
	}
	z, _, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
		d.IsPrimary = z.IsPrimary()
	}
	if e == nil && !z.IsPrimary() {
		d.Error = "Records may only be changed on primary zones."
	}
	ttl, parseErr := strconv.ParseUint(strings.TrimSpace(d.Form["ttl"]), 10, 32)
	if parseErr != nil || d.Form["name"] == "" || d.Form["type"] == "" || strings.TrimSpace(d.Form["data"]) == "" {
		d.Error = "Name, type and data are required; TTL must be an integer between 0 and 4294967295."
	}
	if strings.EqualFold(d.Form["type"], "SOA") {
		d.Error = "SOA is managed by zone replacement, not record CRUD."
	}
	if d.ETag == "" {
		d.Error = "No current ETag. Reload the record form to prevent overwriting concurrent changes."
	}
	if d.Error != "" {
		s.render(w, r, "record-form", "DNS record", "Modify an authoritative zone.", "zones", "DNS / ZONES / RECORDS", d)
		return
	}
	payload := map[string]any{"name": strings.TrimSpace(d.Form["name"]), "type": strings.ToUpper(d.Form["type"]), "ttl": ttl, "data": recordData(d.Form["type"], d.Form["data"])}
	method, path, notice := "POST", "/api/v1/zones/"+easydns.Escape(zone)+"/records", "record-added"
	if id != "" {
		method = "PUT"
		path += "/" + easydns.Escape(id)
		notice = "record-updated"
	}
	var out any
	e = s.api.Write(r.Context(), method, path, payload, d.ETag, &out)
	if e != nil {
		if ae, ok := e.(*easydns.Error); ok && ae.Status == 412 {
			// Preserve unsaved record edits; keep the stale ETag to prevent an
			// accidental overwrite on a blind retry.
			d.Error = "Zone was changed by another administrator. Your entries are preserved below; copy them before reloading the editor. " + e.Error()
			s.render(w, r, "record-form", "Zone changed - unsaved DNS record", "The record was not saved; reload to obtain a new serial guard.", "zones", "DNS / ZONES / RECORDS", d)
			return
		}
		d.Error = e.Error()
		s.render(w, r, "record-form", "DNS record", "Modify an authoritative zone.", "zones", "DNS / ZONES / RECORDS", d)
		return
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/records?notice="+notice)
}
func (s *Server) conflict(w http.ResponseWriter, r *http.Request, zone, msg string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Error: msg}
	s.render(w, r, "conflict", "Zone changed", "Another modification changed the zone serial. Reload records before editing again.", "zones", "DNS / ZONES / CONFLICT", d)
}
func (s *Server) recordDeleteForm(w http.ResponseWriter, r *http.Request, zone, id string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Action: "record"}
	rec, etag, e := s.findRecord(r.Context(), zone, id, getInt(r.URL.Query().Get("page"), 1, 1, 100000))
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Record = rec
		d.ETag = etag
		if strings.EqualFold(rec.Type, "SOA") {
			d.Error = "SOA cannot be deleted using the record API."
		}
	}
	s.render(w, r, "delete-confirm", "Delete DNS record", "Confirm permanent removal of a DNS record.", "zones", "DNS / ZONES / RECORDS / DELETE", d)
}
func (s *Server) recordDelete(w http.ResponseWriter, r *http.Request, zone, id string) {
	if r.FormValue("confirm") != "DELETE" {
		http.Error(w, "Type DELETE to confirm", 400)
		return
	}
	etag := r.FormValue("etag")
	if etag == "" {
		http.Error(w, "Missing zone serial. Reload.", 409)
		return
	}
	if e := s.api.Write(r.Context(), "DELETE", "/api/v1/zones/"+easydns.Escape(zone)+"/records/"+easydns.Escape(id), nil, etag, nil); e != nil {
		if ae, ok := e.(*easydns.Error); ok && ae.Status == 412 {
			s.conflict(w, r, zone, e.Error())
			return
		}
		d := PageData{Error: e.Error(), Action: "record", Record: easydns.Record{ID: id}, ZoneURL: "/zones/" + easydns.Escape(zone), ETag: etag}
		s.render(w, r, "delete-confirm", "Delete DNS record", "Delete operation failed.", "zones", "DNS / ZONES / DELETE", d)
		return
	}
	redirect(w, r, "/zones/"+easydns.Escape(zone)+"/records?notice=record-deleted")
}

// Only API-created zone definitions are mutable. File-backed zones retain
// their ownership boundary; the web UI never edits config.yaml directly.
func (s *Server) zoneSettingsForm(w http.ResponseWriter, r *http.Request, zone string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Form: map[string]string{}}
	z, _, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
		d.ETag = z.SettingsETag
		d.Form = map[string]string{
			"transfer_acl":         strings.Join(z.Config.TransferACL, "\n"),
			"notify":               strings.Join(z.Config.Notify, "\n"),
			"primaries":            strings.Join(z.Config.Primaries, "\n"),
			"allow_notify":         strings.Join(z.Config.AllowNotify, "\n"),
			"views":                strings.Join(z.Config.Views, "\n"),
			"journal_size":         fmt.Sprint(z.Config.JournalSize),
			"update_keys":          strings.Join(z.Config.UpdateKeys, "\n"),
			"update_acl":           strings.Join(z.Config.UpdateACL, "\n"),
			"transfer_prefer":      z.Config.Transfer.Prefer,
			"transfer_timeout":     z.Config.Transfer.Timeout,
			"transfer_max_records": fmt.Sprint(z.Config.Transfer.MaxRecords),
		}
		if z.Config.Transfer.Prefer == "" {
			d.Form["transfer_prefer"] = "ixfr"
		}
		if z.Config.Transfer.Timeout == "" {
			d.Form["transfer_timeout"] = "120s"
		}
		if z.Config.Transfer.MaxRecords == 0 {
			d.Form["transfer_max_records"] = "2000000"
		}
		if z.Config.Transfer.FallbackAXFR {
			d.Form["transfer_fallback_axfr"] = "on"
		}
		if z.Config.Transfer.TSIGKey != nil {
			d.Form["transfer_client_tsig_key"] = *z.Config.Transfer.TSIGKey
		}
		if t := z.Config.Transfer.TLS; t != nil {
			d.Form["transfer_tls_name"] = t.Name
			d.Form["transfer_tls_ca"] = t.CAFile
			d.Form["transfer_tls_pins"] = strings.Join(t.PinSHA256, "\n")
		}
		if z.Config.TransferRequireTLS {
			d.Form["transfer_require_tls"] = "on"
		}
		if z.Config.TransferTSIGKey != nil {
			d.Form["transfer_tsig_key"] = *z.Config.TransferTSIGKey
		}
		if z.Config.NotifyTSIGKey != nil {
			d.Form["notify_tsig_key"] = *z.Config.NotifyTSIGKey
		}
	}
	s.render(w, r, "zone-settings", "Zone settings", "Manage transfer and NOTIFY settings of an API-created zone.", "zones", "DNS / ZONES / SETTINGS", d)
}

func (s *Server) zoneSettingsSave(w http.ResponseWriter, r *http.Request, zone string) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Form: formValues(r, "transfer_acl", "notify", "primaries", "allow_notify", "views", "transfer_tsig_key", "notify_tsig_key", "transfer_prefer", "transfer_fallback_axfr", "transfer_timeout", "transfer_max_records", "transfer_client_tsig_key", "transfer_tls_name", "transfer_tls_ca", "transfer_tls_pins", "transfer_require_tls", "journal_size", "update_keys", "update_acl")}
	d.ETag = strings.TrimSpace(r.FormValue("settings_etag"))
	z, _, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
		if !z.APIManaged {
			d.Error = "This zone is defined in a configuration file. Its settings cannot be edited via API."
		}
	}
	body := map[string]any{
		"transfer_acl": splitLines(d.Form["transfer_acl"]),
		"views":        splitLines(d.Form["views"]),
	}
	if z.IsSecondary() {
		body["primaries"] = splitLines(d.Form["primaries"])
		body["allow_notify"] = splitLines(d.Form["allow_notify"])
		if len(splitLines(d.Form["primaries"])) == 0 {
			d.Error = "A secondary zone requires at least one primary DNS address."
		}
		prefer := strings.ToLower(strings.TrimSpace(d.Form["transfer_prefer"]))
		timeout := strings.TrimSpace(d.Form["transfer_timeout"])
		max, maxErr := strconv.ParseUint(strings.TrimSpace(d.Form["transfer_max_records"]), 10, 64)
		duration, durationErr := time.ParseDuration(timeout)
		if prefer != "ixfr" && prefer != "axfr" {
			d.Error = "Transfer preference must be IXFR or AXFR."
		} else if durationErr != nil || duration <= 0 || duration > 365*24*time.Hour {
			d.Error = "Transfer timeout must be a positive duration such as 30s, 2m or 1h (max 365 days)."
		} else if maxErr != nil || max < 1 || max > 10_000_000 {
			d.Error = "Maximum transfer records must be between 1 and 10,000,000."
		} else {
			transfer := map[string]any{
				"prefer": prefer, "fallback_axfr": d.Form["transfer_fallback_axfr"] == "on",
				"tsig_key": emptyToNil(d.Form["transfer_client_tsig_key"]),
				"timeout":  timeout, "max_records": max,
			}
			if z.Since0114() { // older servers refuse the field
				name := strings.TrimSpace(d.Form["transfer_tls_name"])
				ca, pins := strings.TrimSpace(d.Form["transfer_tls_ca"]), splitLines(d.Form["transfer_tls_pins"])
				if name != "" {
					transfer["tls"] = easydns.TransferTLS{Name: name, CAFile: ca, PinSHA256: pins}
				} else if ca != "" || len(pins) > 0 {
					d.Error = "Transfers over TLS need the name in the certificate of the primary."
				} else {
					transfer["tls"] = nil
				}
			}
			body["transfer"] = transfer
		}
	} else if z.IsPrimary() {
		body["notify"] = splitLines(d.Form["notify"])
		if z.Since0114() {
			body["transfer_require_tls"] = d.Form["transfer_require_tls"] == "on"
		}
		body["transfer_tsig_key"] = strings.TrimSpace(d.Form["transfer_tsig_key"])
		body["notify_tsig_key"] = strings.TrimSpace(d.Form["notify_tsig_key"])
		journal, parseErr := strconv.ParseUint(strings.TrimSpace(d.Form["journal_size"]), 10, 64)
		if parseErr != nil || journal > 100_000 {
			d.Error = "IXFR journal size must be between 0 and 100,000."
		} else {
			body["journal_size"] = journal
		}
		updateKeys, updateACL := splitLines(d.Form["update_keys"]), splitLines(d.Form["update_acl"])
		if len(updateKeys) == 0 && len(updateACL) > 0 {
			d.Error = "Source restrictions require a TSIG update key. Unsigned DNS updates cannot be enabled in the panel."
		} else {
			body["update_keys"] = updateKeys
			body["update_acl"] = updateACL
		}
	}
	if d.Error == "" {
		if e := s.api.Write(r.Context(), "PUT", "/api/v1/zones/"+easydns.Escape(zone)+"/settings", body, d.ETag, nil); e != nil {
			if apiErr, ok := e.(*easydns.Error); ok && apiErr.Status == http.StatusPreconditionFailed {
				d.Error = "Zone settings were modified elsewhere. Reload this form to review the current configuration before retrying."
			} else {
				d.Error = e.Error()
			}
		} else {
			redirect(w, r, d.ZoneURL+"/operations?notice=zone-settings")
			return
		}
	}
	s.render(w, r, "zone-settings", "Zone settings", "Edit configuration of an API-created zone.", "zones", "DNS / ZONES / SETTINGS", d)
}

func (s *Server) zoneExport(w http.ResponseWriter, r *http.Request, zone string) {
	var snapshot struct {
		ZoneFile string `json:"zone_file"`
	}
	if e := s.get(r.Context(), "/api/v1/zones/"+easydns.Escape(zone)+"/file", &snapshot); e != nil {
		http.Error(w, "Zone export failed: "+e.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="easydns-zone-export.txt"`)
	_, _ = fmt.Fprint(w, snapshot.ZoneFile)
}

func (s *Server) zoneReplaceForm(w http.ResponseWriter, r *http.Request, zone string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Form: map[string]string{}}
	z, etag, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
		d.ETag = etag
		d.IsPrimary = z.IsPrimary()
		var snapshot struct {
			ZoneFile string `json:"zone_file"`
		}
		if tag, err := s.api.Get(r.Context(), "/api/v1/zones/"+easydns.Escape(zone)+"/file", &snapshot); err != nil {
			d.Error = "Could not load the current zone snapshot: " + err.Error()
		} else {
			d.Form["zone_file"] = snapshot.ZoneFile
			if tag != "" {
				d.ETag = tag
			}
		}
	}
	s.render(w, r, "replace-zone", "Replace zone file", "Review and edit the current exported zone snapshot.", "zones", "DNS / ZONES / REPLACE", d)
}
func (s *Server) zoneReplace(w http.ResponseWriter, r *http.Request, zone string) {
	r.Body = http.MaxBytesReader(w, r.Body, 24<<20)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Invalid zone file submission (form payload exceeds 24 MiB).", http.StatusRequestEntityTooLarge)
		return
	}
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Zone: easydns.Zone{Name: zone, Kind: "primary"}, ETag: r.FormValue("etag"), Form: formValues(r, "zone_file")}
	if len(d.Form["zone_file"]) > 8<<20 {
		d.Error = "Zone file exceeds the 8 MiB editor limit. Use a smaller zone or the file-based configuration workflow."
	} else if d.ETag == "" || d.Form["zone_file"] == "" || r.FormValue("confirm") != "REPLACE" {
		d.Error = "Full zone file, current ETag and the word REPLACE are required."
	} else {
		var result struct {
			Serial    *uint32 `json:"serial"`
			Unchanged bool    `json:"unchanged"`
		}
		e := s.api.Write(r.Context(), "PUT", "/api/v1/zones/"+easydns.Escape(zone), map[string]string{"zone_file": d.Form["zone_file"]}, d.ETag, &result)
		if e == nil {
			if result.Serial == nil {
				d.Error = "The EasyDNS API did not confirm the zone serial; refresh the zone and check its contents before retrying."
			} else if result.Unchanged {
				redirect(w, r, d.ZoneURL+"?notice=zone-unchanged")
				return
			} else {
				redirect(w, r, d.ZoneURL+"?notice=zone-replaced")
				return
			}
		}
		if ae, ok := e.(*easydns.Error); ok && ae.Status == http.StatusPreconditionFailed {
			// The operator's complete edits must survive a conflict; redirecting
			// to the generic conflict page previously discarded their form.
			d.Error = "Zone changed since you opened the editor. Your text is preserved below; copy it, reload the current snapshot and merge the changes before saving. " + e.Error()
		} else if e != nil {
			d.Error = e.Error()
		}
	}
	s.render(w, r, "replace-zone", "Replace zone file", "Submit a complete zone file.", "zones", "DNS / ZONES / REPLACE", d)
}
func (s *Server) zoneDeleteForm(w http.ResponseWriter, r *http.Request, zone string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Action: "zone"}
	z, _, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
	}
	s.render(w, r, "delete-confirm", "Delete zone", "Only API-created zones can be deleted. File-configured zones return HTTP 409.", "zones", "DNS / ZONES / DELETE", d)
}
func (s *Server) zoneDelete(w http.ResponseWriter, r *http.Request, zone string) {
	if r.FormValue("confirm") != zone {
		d := PageData{Error: "Type the full zone name exactly to confirm.", ZoneURL: "/zones/" + easydns.Escape(zone), Zone: easydns.Zone{Name: zone}, Action: "zone"}
		s.render(w, r, "delete-confirm", "Delete zone", "Confirm deletion.", "zones", "DNS / ZONES / DELETE", d)
		return
	}
	e := s.api.Write(r.Context(), "DELETE", "/api/v1/zones/"+easydns.Escape(zone), nil, "", nil)
	if e != nil {
		d := PageData{Error: e.Error(), ZoneURL: "/zones/" + easydns.Escape(zone), Zone: easydns.Zone{Name: zone}, Action: "zone"}
		s.render(w, r, "delete-confirm", "Delete zone", "Delete failed.", "zones", "DNS / ZONES / DELETE", d)
		return
	}
	redirect(w, r, "/zones?notice=zone-deleted")
}
func (s *Server) zoneAction(w http.ResponseWriter, r *http.Request, zone, action string) {
	d := PageData{ZoneURL: "/zones/" + easydns.Escape(zone), Tab: "operations"}
	z, _, e := s.readZone(r.Context(), zone)
	if e != nil {
		d.Error = e.Error()
	} else {
		d.Zone = z
		d.IsPrimary = z.IsPrimary()
	}
	if e == nil && action == "sync" && !z.IsSecondary() {
		d.Error = "Sync is only valid for a secondary zone."
	}
	if e == nil && action == "notify" && len(z.Config.Notify) == 0 {
		d.Error = "No NOTIFY targets configured for this zone."
	}
	if d.Error == "" {
		if r.FormValue("confirm") != "yes" {
			d.Error = "Confirm the requested zone operation."
		} else {
			var result any
			err := s.api.Write(r.Context(), "POST", "/api/v1/zones/"+easydns.Escape(zone)+"/"+action, nil, "", &result)
			if err != nil {
				d.Error = err.Error()
			} else {
				redirect(w, r, d.ZoneURL+"/operations?notice="+map[string]string{"sync": "synced", "notify": "notified"}[action])
				return
			}
		}
	}
	s.render(w, r, "zone", "Zone · "+zone, "Zone operations.", "zones", "DNS / ZONES / "+zone, d)
}

// Empty form fields become JSON null for optional transfer client key names.
func emptyToNil(v string) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}
