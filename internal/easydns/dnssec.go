package easydns

import (
	"encoding/json"
	"fmt"
	"time"
)

// DNSSECInfo is the typed representation of EasyDNS zone-detail `dnssec`.
// Unknown fields are left in the original zone JSON and can still be inspected.
type DNSSECInfo struct {
	Denial       string      `json:"denial"`
	NSEC3        *NSEC3Info  `json:"nsec3"`
	Keys         []DNSSECKey `json:"keys"`
	DS           []string    `json:"ds"`
	PendingDS    []uint16    `json:"pending_ds"`
	NextKeyEvent *uint64     `json:"next_key_event"`
}
type NSEC3Info struct {
	Iterations uint32 `json:"iterations"`
	Salt       string `json:"salt"`
	OptOut     bool   `json:"opt_out"`
}
type DNSSECKey struct {
	Tag       uint16    `json:"tag"`
	Role      string    `json:"role"`
	Algorithm string    `json:"algorithm"`
	State     string    `json:"state"`
	Managed   bool      `json:"managed"`
	Timing    KeyTiming `json:"timing"`
	NextEvent *uint64   `json:"next_event"`
}
type KeyTiming struct {
	Created   uint64  `json:"created"`
	Published uint64  `json:"published"`
	Active    *uint64 `json:"active"`
	Retired   *uint64 `json:"retired"`
	Removed   *uint64 `json:"removed"`
	DSSeen    *uint64 `json:"ds_seen"`
	Successor *uint16 `json:"successor"`
}

func parseDate(t *uint64) string {
	if t == nil || *t == 0 || *t > 253402300799 {
		return "none"
	}
	return time.Unix(int64(*t), 0).UTC().Format("2006-01-02 15:04 UTC")
}
func (d DNSSECInfo) NextEventText() string { return parseDate(d.NextKeyEvent) }
func (k DNSSECKey) NextEventText() string  { return parseDate(k.NextEvent) }
func (k DNSSECKey) PublishedText() string  { return parseDate(&k.Timing.Published) }
func (k DNSSECKey) ActiveText() string     { return parseDate(k.Timing.Active) }
func (k DNSSECKey) RetiredText() string    { return parseDate(k.Timing.Retired) }
func (k DNSSECKey) DSSeenText() string     { return parseDate(k.Timing.DSSeen) }
func (k DNSSECKey) SuccessorText() string {
	if k.Timing.Successor == nil {
		return "none"
	}
	return fmt.Sprint(*k.Timing.Successor)
}
func ParseDNSSEC(raw map[string]any) (*DNSSECInfo, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var info DNSSECInfo
	if err := json.Unmarshal(b, &info); err != nil {
		return nil, fmt.Errorf("invalid DNSSEC zone response: %w", err)
	}
	return &info, nil
}
