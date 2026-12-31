package server

import (
	"context"
	"fmt"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/multiserver"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTransferAuditArchivesSurviveRestartAndRemainScoped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.edkv")
	db, err := statekv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{historyDB: db, retentionDays: 30}
	now := time.Now().Unix()
	records := []easydns.Transfer{{TimeUnix: now - 120, Kind: "axfr", Direction: "inbound", Peer: "192.0.2.1:53", OK: true}, {TimeUnix: now - 35*86400, Kind: "ixfr", Peer: "expired", OK: false}}
	for i := 0; i < 2; i++ {
		if err := s.archiveTransfers("node1", "one.example.", records); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.archiveAudit("node1", []easydns.AuditItem{{TimeUnix: now - 20, Actor: "admin", Action: "zone-create", Target: "one.example."}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = statekv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.historyDB = db
	if rows, err := s.storedTransfers("node1", "one.example"); err != nil || len(rows) != 1 || rows[0].Peer != "192.0.2.1:53" {
		t.Fatalf("transfers: %+v %v", rows, err)
	}
	if rows, err := s.storedTransfers("node1", "two.example"); err != nil || len(rows) != 0 {
		t.Fatalf("cross-zone history: %+v %v", rows, err)
	}
	if rows, err := s.storedTransfers("node2", "one.example"); err != nil || len(rows) != 0 {
		t.Fatalf("cross-node history: %+v %v", rows, err)
	}
	if rows, err := s.storedAudit("node1", 0); err != nil || len(rows) != 1 || rows[0].Action != "zone-create" {
		t.Fatalf("audit: %+v %v", rows, err)
	}
	if err := db.Compact(time.Now()); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.storedTransfers("node1", "one.example."); err != nil || len(rows) != 1 {
		t.Fatalf("compaction lost records: %+v %v", rows, err)
	}
}
func TestBackgroundCaptureAndDNSSECUI(t *testing.T) {
	now := time.Now().Unix()
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/audit":
			fmt.Fprintf(w, `{"items":[{"time_unix":%d,"actor":"admin","action":"zone-create","target":"one.example."}]}`, now)
		case r.URL.Path == "/api/v1/zones":
			fmt.Fprint(w, `{"items":[{"name":"one.example."}],"pagination":{"page":1,"per_page":500,"total":1}}`)
		case strings.HasSuffix(r.URL.Path, "/transfers"):
			fmt.Fprintf(w, `{"items":[{"time_unix":%d,"kind":"axfr","direction":"inbound","peer":"192.0.2.1","ok":true}]}`, now)
		case r.URL.Path == "/api/v1/zones/one.example./dnssec":
			http.NotFound(w, r) // before 0.1.15: the state comes with the zone
		case r.URL.Path == "/api/v1/zones/one.example.":
			fmt.Fprint(w, `{"name":"one.example.","kind":"primary","loaded":true,"dnssec":{"denial":"nsec3","nsec3":{"iterations":0,"salt":"ab12","opt_out":false},"keys":[{"tag":354,"role":"csk","algorithm":"EcdsaP256Sha256","state":"active","managed":true,"timing":{"published":1760000000,"active":1760000000},"next_event":1761000000}],"ds":["354 13 2 ABCDEF<script>alert(1)</script>"],"pending_ds":[354],"next_key_event":1761000000}}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	})
	s := testPanel(t, backend)
	db, err := statekv.Open(filepath.Join(t.TempDir(), "archive.edkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.historyDB = db
	s.retentionDays = 30
	node := s.nodes.All()[0]
	if err := s.captureNodeEvents(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	key := multiserver.StorageID(node)
	if rows, err := s.storedTransfers(key, "one.example."); err != nil || len(rows) != 1 {
		t.Fatalf("background transfer capture failed %+v %v", rows, err)
	}
	if rows, err := s.storedAudit(key, 0); err != nil || len(rows) != 1 {
		t.Fatalf("background audit capture failed %+v %v", rows, err)
	}
	w := panelRequest(t, s, "GET", "/zones/one.example./dnssec", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "needs EasyDNS 0.1.15") || !strings.Contains(w.Body.String(), "NSEC3 (0 iterations, salt ab12)") || !strings.Contains(w.Body.String(), "ABCDEF&lt;script&gt;") || strings.Contains(w.Body.String(), "ABCDEF<script>") {
		t.Fatalf("DNSSEC structured template not escaped: %d %s", w.Code, w.Body.String())
	}
	w = panelRequest(t, s, "GET", "/zones", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Add secondary zone") || !strings.Contains(w.Body.String(), "Add primary zone") || strings.Count(w.Body.String(), "btn-ui btn-primary-ui") < 2 {
		t.Fatalf("zone action buttons not consistent: %d", w.Code)
	}
}
