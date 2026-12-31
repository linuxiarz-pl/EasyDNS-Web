package server

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// StartZone is one line of the zone list on the start page. Next is a time
// reported by EasyDNS, never an estimate.
type StartZone struct {
	easydns.Zone
	Signed string
	Next   string
	Late   bool
}

// RouteStop is one step of a zone's last change.
type RouteStop struct {
	Time, Title, Detail string
	Late                bool
}

const startZones = 500
const startRows = 12

func boardTime(t time.Time) string {
	if t.IsZero() {
		return "now"
	}
	t = t.Local()
	now := time.Now()
	switch {
	case t.Format("20060102") == now.Format("20060102"):
		return t.Format("15:04")
	case t.Year() == now.Year() || t.Sub(now).Abs() < 90*24*time.Hour:
		return t.Format("2 Jan")
	default:
		return t.Format("Jan 2006")
	}
}

// span prints a duration the way it is said: "2 d 4 h", "30 min".
func span(d time.Duration) string {
	d = d.Abs()
	days, hours, mins := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%d d %d h", days, hours)
	case days > 0:
		return fmt.Sprintf("%d d", days)
	case hours > 0 && mins > 0:
		return fmt.Sprintf("%d h %d min", hours, mins)
	case hours > 0:
		return fmt.Sprintf("%d h", hours)
	case mins > 0:
		return fmt.Sprintf("%d min", mins)
	default:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
}
func ttlText(ttl uint32) string {
	if ttl%60 != 0 {
		return fmt.Sprintf("%d s", ttl)
	}
	return span(time.Duration(ttl) * time.Second)
}
func unixPtr(v *int64) time.Time {
	if v == nil || *v <= 0 {
		return time.Time{}
	}
	return time.Unix(*v, 0)
}
func zoneLate(z easydns.Zone) bool {
	return z.IsSecondary() && (z.Expired || z.Status.LastError != nil && *z.Status.LastError != "")
}

func zoneNext(z easydns.Zone, now time.Time) (string, bool) {
	if z.Expired {
		return "expired", true
	}
	if exp := unixPtr(z.Status.ExpiresAtUnix); zoneLate(z) {
		if exp.After(now) {
			return "expires in " + span(exp.Sub(now)), true
		}
		return "sync failed", true
	}
	if next := unixPtr(z.Status.NextRefreshUnix); z.IsSecondary() && next.After(now) {
		return "refresh " + boardTime(next), false
	}
	if info, err := easydns.ParseDNSSEC(z.DNSSEC); err == nil && info != nil && info.NextKeyEvent != nil && *info.NextKeyEvent < 253402300799 {
		if at := time.Unix(int64(*info.NextKeyEvent), 0); at.After(now) {
			return "key event in " + span(at.Sub(now)), false
		}
	}
	return "", false
}

// startPage lists the zones that need attention first, then the rest in the
// order EasyDNS returns them.
func (s *Server) startPage(ctx context.Context, d *PageData) {
	now := time.Now()
	var zones easydns.Page[easydns.Zone]
	if err := s.get(ctx, fmt.Sprintf("/api/v1/zones?page=1&per_page=%d", startZones), &zones); err != nil {
		d.StartNote = "The zone list is missing: " + err.Error()
	} else if zones.Pagination.Total > len(zones.Items) {
		d.StartNote = fmt.Sprintf("Delays were checked in the first %d of %d zones.", len(zones.Items), zones.Pagination.Total)
	}
	d.ZoneTotal = zones.Pagination.Total
	var late, rest []StartZone
	for _, z := range zones.Items {
		row := StartZone{Zone: z, Signed: "off"}
		row.Next, row.Late = zoneNext(z, now)
		if z.IsPrimary() {
			d.PrimaryTotal++
		} else {
			d.SecondaryTotal++
			row.Signed = "from primary"
		}
		switch {
		case len(z.DNSSEC) > 0 || z.Signed != nil && *z.Signed:
			row.Signed = "signed"
		case z.IsPrimary() && z.Signed == nil:
			row.Signed = "not reported"
		}
		if row.Late {
			late = append(late, row)
		} else {
			rest = append(rest, row)
		}
	}
	d.LateTotal = len(late)
	d.Delayed = head(late, 3)
	d.StartZones = head(append(late, rest...), startRows)
	name := s.selectedNode.Name
	switch {
	case d.Status.Version == "" && d.Status.Mode == "" && d.Health.Status == "":
		d.Headline = name + " does not answer"
	case d.Health.Status != "" && d.Health.Status != "ok" && len(late) == 0:
		d.Headline = name + " is running with problems"
	default:
		d.Headline = name + " is answering"
	}
}
func head[T any](v []T, n int) []T {
	if len(v) > n {
		return v[:n]
	}
	return v
}

// zoneRoute follows the current serial: the change, NOTIFY, then each server
// that fetched it. A step without a reported time says so instead of guessing.
func (s *Server) zoneRoute(ctx context.Context, z easydns.Zone) []RouteStop {
	var stops []RouteStop
	if z.IsSecondary() {
		last, next, exp := unixPtr(z.Status.LastSuccessUnix), unixPtr(z.Status.NextRefreshUnix), unixPtr(z.Status.ExpiresAtUnix)
		if !last.IsZero() {
			stops = append(stops, RouteStop{Time: boardTime(last), Title: "Last good sync", Detail: "serial " + z.SerialText()})
		}
		if zoneLate(z) {
			msg := "The zone expired"
			if z.Status.LastError != nil && *z.Status.LastError != "" {
				msg = *z.Status.LastError
			}
			at := ""
			if t := unixPtr(z.Status.LastRefreshUnix); !t.IsZero() {
				at = boardTime(t)
			}
			stops = append(stops, RouteStop{Time: at, Title: "Sync failed", Detail: msg, Late: true})
		}
		if !next.IsZero() {
			stops = append(stops, RouteStop{Time: boardTime(next), Title: "Next refresh"})
		}
		if !exp.IsZero() && !z.Expired {
			stops = append(stops, RouteStop{Time: boardTime(exp), Title: "Expires", Detail: "if no sync succeeds before then", Late: zoneLate(z)})
		}
		return stops
	}
	if !z.IsPrimary() {
		return nil
	}
	var audit struct {
		Items []easydns.AuditItem `json:"items"`
	}
	if s.get(ctx, "/api/v1/audit?n=200", &audit) == nil {
		sort.SliceStable(audit.Items, func(i, j int) bool { return audit.Items[i].TimeUnix > audit.Items[j].TimeUnix })
		bare := strings.ToLower(strings.TrimSuffix(z.Name, "."))
		for _, a := range audit.Items {
			target := strings.ToLower(a.Target)
			if target != bare && target != bare+"." && !strings.HasPrefix(target, bare+"./") && !strings.HasPrefix(target, bare+"/") {
				continue
			}
			detail := a.Detail
			if a.Actor != "" {
				detail = strings.TrimPrefix(detail+", by "+a.Actor, ", ")
			}
			stops = append(stops, RouteStop{Time: boardTime(time.Unix(a.TimeUnix, 0)), Title: a.Action, Detail: detail})
			break
		}
	}
	if n := len(z.Config.Notify); n > 0 {
		stop := RouteStop{Title: "NOTIFY", Detail: fmt.Sprintf("%d configured, %d sent since start", n, z.Status.NotifiesSent)}
		if z.Status.NotifiesFailed > 0 {
			stop.Detail += fmt.Sprintf(", %d failed", z.Status.NotifiesFailed)
			stop.Late = true
		}
		stops = append(stops, stop)
	}
	var transfers struct {
		Items []easydns.Transfer `json:"items"`
	}
	if z.Serial != nil && s.get(ctx, "/api/v1/zones/"+easydns.Escape(z.Name)+"/transfers", &transfers) == nil {
		sort.SliceStable(transfers.Items, func(i, j int) bool { return transfers.Items[i].TimeUnix < transfers.Items[j].TimeUnix })
		seen := map[string]bool{}
		for _, t := range transfers.Items {
			if !t.OK || t.Serial == nil || *t.Serial != *z.Serial || !strings.HasPrefix(strings.ToLower(t.Direction), "out") || seen[t.Peer] || len(seen) >= 6 {
				continue
			}
			seen[t.Peer] = true
			stops = append(stops, RouteStop{Time: boardTime(time.Unix(t.TimeUnix, 0)), Title: t.Peer, Detail: "has serial " + z.SerialText()})
		}
	}
	return stops
}

// relativeName writes a name the way a zone file does under $ORIGIN.
func relativeName(name, origin string) string {
	n, o := strings.TrimSuffix(name, "."), strings.TrimSuffix(origin, ".")
	if strings.EqualFold(n, o) {
		return "@"
	}
	if cut := len(n) - len(o) - 1; cut > 0 && n[cut] == '.' && strings.EqualFold(n[cut+1:], o) {
		return n[:cut]
	}
	return name
}
