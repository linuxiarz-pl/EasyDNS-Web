package easydns

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTypedDNSSECParsesNativeZoneJSON(t *testing.T) {
	raw := `{"denial":"nsec3","nsec3":{"iterations":0,"salt":"deadbeef","opt_out":false},"keys":[{"tag":12345,"role":"csk","algorithm":"EcdsaP256Sha256","state":"active","managed":true,"timing":{"created":1760000000,"published":1760000000,"active":1760000000,"removed":null,"successor":23456},"next_event":1762000000}],"ds":["12345 13 2 ABCDEF"],"pending_ds":[23456],"next_key_event":1762000000,"extra_field":"future"}`
	var v map[string]any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	x, err := ParseDNSSEC(v)
	if err != nil || x.Denial != "nsec3" || x.NSEC3.Salt != "deadbeef" || len(x.Keys) != 1 || x.Keys[0].Tag != 12345 || x.Keys[0].Timing.Successor == nil || len(x.DS) != 1 || x.NextEventText() != time.Unix(1762000000, 0).Format("2006-01-02 15:04") {
		t.Fatalf("parsed=%+v err=%v", x, err)
	}
	y, err := ParseDNSSEC(nil)
	if err != nil || y != nil {
		t.Fatal("unsigned status should be nil")
	}
	_, err = ParseDNSSEC(map[string]any{"keys": "not-an-array"})
	if err == nil {
		t.Fatal("bad status silently accepted")
	}
}
