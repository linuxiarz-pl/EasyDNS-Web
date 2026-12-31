package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/multiserver"
)

const archivePollInterval = 2 * time.Minute
const maxZonesPerPoll = 5000

func eventPrefix(kind, nodeID, zone string) string {
	zoneHash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSuffix(zone, "."))))
	return fmt.Sprintf("%s/%s/%s/", kind, nodeID, hex.EncodeToString(zoneHash[:12]))
}
func eventKey(kind, nodeID, zone string, epoch int64, raw []byte) string {
	digest := sha256.Sum256(raw)
	return fmt.Sprintf("%s%020d/%s", eventPrefix(kind, nodeID, zone), epoch, hex.EncodeToString(digest[:12]))
}
func eventBytes(v any) ([]byte, error) {
	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(v)
	return buf.Bytes(), err
}
func (s *Server) archiveTransfers(nodeID, zone string, items []easydns.Transfer) error {
	if s.historyDB == nil {
		return nil
	}
	now := time.Now()
	cutoff := now.Add(-time.Duration(s.retentionDays) * 24 * time.Hour)
	for _, v := range items {
		ts := time.Unix(v.TimeUnix, 0)
		if v.TimeUnix <= 0 || ts.Before(cutoff) || ts.After(now.Add(time.Minute)) {
			continue
		}
		raw, err := eventBytes(v)
		if err != nil {
			return err
		}
		_, err = s.historyDB.PutIfAbsent(eventKey("t", nodeID, zone, v.TimeUnix, raw), raw, ts.Add(time.Duration(s.retentionDays)*24*time.Hour))
		if err != nil {
			return err
		}
	}
	return nil
}
func (s *Server) storedTransfers(nodeID, zone string) ([]easydns.Transfer, error) {
	if s.historyDB == nil {
		return nil, nil
	}
	prefix := eventPrefix("t", nodeID, zone)
	rows, err := s.historyDB.Scan(prefix, prefix, time.Now(), 0)
	if err != nil {
		return nil, err
	}
	out := make([]easydns.Transfer, 0, len(rows))
	for _, row := range rows {
		var entry easydns.Transfer
		if err := gob.NewDecoder(bytes.NewReader(row.Value)).Decode(&entry); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TimeUnix > out[j].TimeUnix })
	return out, nil
}
func (s *Server) archiveAudit(nodeID string, items []easydns.AuditItem) error {
	if s.historyDB == nil {
		return nil
	}
	now := time.Now()
	cutoff := now.Add(-time.Duration(s.retentionDays) * 24 * time.Hour)
	for _, v := range items {
		ts := time.Unix(v.TimeUnix, 0)
		if v.TimeUnix <= 0 || ts.Before(cutoff) || ts.After(now.Add(time.Minute)) {
			continue
		}
		raw, err := eventBytes(v)
		if err != nil {
			return err
		}
		_, err = s.historyDB.PutIfAbsent(eventKey("a", nodeID, "", v.TimeUnix, raw), raw, ts.Add(time.Duration(s.retentionDays)*24*time.Hour))
		if err != nil {
			return err
		}
	}
	return nil
}

// storedAudit returns the newest saved events, all of them when limit is 0.
func (s *Server) storedAudit(nodeID string, limit int) ([]easydns.AuditItem, error) {
	if s.historyDB == nil {
		return nil, nil
	}
	prefix := eventPrefix("a", nodeID, "")
	rows, err := s.historyDB.Latest(prefix, time.Now(), limit)
	if err != nil {
		return nil, err
	}
	result := make([]easydns.AuditItem, 0, len(rows))
	for _, row := range rows {
		var entry easydns.AuditItem
		if err := gob.NewDecoder(bytes.NewReader(row.Value)).Decode(&entry); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].TimeUnix > result[j].TimeUnix })
	return result, nil
}

// captureEvents continually archives the bounded in-memory transfer and audit
// logs exposed by EasyDNS. Without the panel running, events older than the
// server's API ring are irrecoverable; this is intentionally not claimed as a
// durable EasyDNS event stream.
func (s *Server) captureEvents(ctx context.Context) {
	poll := func() {
		for _, n := range s.nodes.All() {
			if ctx.Err() != nil {
				return
			}
			nodeCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
			if err := s.captureNodeEvents(nodeCtx, n); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("EasyDNS history capture incomplete", "server_id", n.ID, "error", err)
			}
			cancel()
		}
	}
	poll()
	ticker := time.NewTicker(archivePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}
func (s *Server) captureNodeEvents(ctx context.Context, n multiserver.Node) error {
	_, api, _, ok := s.nodes.Get(n.ID)
	if !ok {
		return errors.New("server removed")
	}
	var errs []error
	var audit struct {
		Items []easydns.AuditItem `json:"items"`
	}
	if _, err := api.Get(ctx, "/api/v1/audit?n=1000", &audit); err != nil {
		errs = append(errs, fmt.Errorf("audit: %w", err))
	} else if err := s.archiveAudit(multiserver.StorageID(n), audit.Items); err != nil {
		errs = append(errs, err)
	}
	for page := 1; page <= 10 && ctx.Err() == nil; page++ {
		var zones easydns.Page[easydns.Zone]
		if _, err := api.Get(ctx, fmt.Sprintf("/api/v1/zones?page=%d&per_page=500", page), &zones); err != nil {
			errs = append(errs, fmt.Errorf("zones: %w", err))
			break
		}
		for _, zone := range zones.Items {
			if ctx.Err() != nil {
				break
			}
			var response struct {
				Items []easydns.Transfer `json:"items"`
			}
			path := "/api/v1/zones/" + url.PathEscape(zone.Name) + "/transfers"
			if _, err := api.Get(ctx, path, &response); err != nil {
				errs = append(errs, fmt.Errorf("transfers for %s: %w", zone.Name, err))
				continue
			}
			if err := s.archiveTransfers(multiserver.StorageID(n), zone.Name, response.Items); err != nil {
				errs = append(errs, err)
			}
		}
		if len(zones.Items) == 0 || page*zones.Pagination.PerPage >= zones.Pagination.Total || page*500 >= maxZonesPerPoll {
			break
		}
	}
	return errors.Join(errs...)
}
func (s *Server) compactHistory(ctx context.Context) {
	// First sweep also discards expired records left from a previous run and
	// rewrites samples saved by panels before 0.4.0, which took 10 times more.
	if err := s.historyDB.Compact(time.Now()); err != nil {
		slog.Error("history compaction failed", "error", err)
	}
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.historyDB.Compact(time.Now()); err != nil {
				slog.Error("history compaction failed", "error", err)
			}
		}
	}
}
