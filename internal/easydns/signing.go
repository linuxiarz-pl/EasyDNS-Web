package easydns

import (
	"fmt"
	"time"
)

// ZoneDNSSEC is `GET /zones/{zone}/dnssec` (EasyDNS 0.1.15).
type ZoneDNSSEC struct {
	Enabled bool `json:"enabled"`
	// "api", "file" or nothing
	Source *string `json:"source"`
	// The zone can be signed here.
	Available bool              `json:"available"`
	Settings  *DNSSECSettings   `json:"settings"`
	Status    *DNSSECInfo       `json:"status"`
	Parent    []DelegationEntry `json:"parent"`
	Waiting   []DelegationEntry `json:"waiting_for_ds"`
	// Only in the answer to "the parent has it".
	CheckedAtParent *bool `json:"checked_at_parent"`
}

func (z ZoneDNSSEC) Editable() bool { return z.Source != nil && *z.Source == "api" }

type DNSSECSettings struct {
	Algorithm       string   `json:"algorithm"`
	Denial          string   `json:"denial"`
	SplitKeys       bool     `json:"split_keys"`
	ZSKLifetimeDays uint64   `json:"zsk_lifetime_days"`
	KSKLifetimeDays uint64   `json:"ksk_lifetime_days"`
	ParentalAgents  []string `json:"parental_agents"`
}

// DelegationEntry is a DS record in the pieces a registrar's form asks for.
type DelegationEntry struct {
	Tag        uint16  `json:"tag"`
	Algorithm  uint8   `json:"algorithm"`
	DigestType uint8   `json:"digest_type"`
	Digest     string  `json:"digest"`
	Record     string  `json:"record"`
	PublicKey  *string `json:"public_key"`
}

func (d DelegationEntry) AlgorithmText() string {
	names := map[uint8]string{8: "RSASHA256", 10: "RSASHA512", 13: "ECDSAP256SHA256", 14: "ECDSAP384SHA384", 15: "ED25519", 16: "ED448"}
	if n := names[d.Algorithm]; n != "" {
		return fmt.Sprintf("%d (%s)", d.Algorithm, n)
	}
	return fmt.Sprint(d.Algorithm)
}

func (d DelegationEntry) DigestTypeText() string {
	names := map[uint8]string{1: "SHA-1", 2: "SHA-256", 4: "SHA-384"}
	if n := names[d.DigestType]; n != "" {
		return fmt.Sprintf("%d (%s)", d.DigestType, n)
	}
	return fmt.Sprint(d.DigestType)
}

// TSIGKey is a key without its secret; Secret is set only in the answer that made it.
type TSIGKey struct {
	Name      string   `json:"name"`
	Algorithm string   `json:"algorithm"`
	AllowMD5  bool     `json:"allow_md5"`
	Source    string   `json:"source"`
	Editable  bool     `json:"editable"`
	UsedBy    []KeyUse `json:"used_by"`
	Secret    string   `json:"secret"`
}

type KeyUse struct {
	Zone string `json:"zone"`
	Use  string `json:"use"`
}

func (u KeyUse) Text() string {
	switch u.Use {
	case "transfer-out":
		return "gives the zone away"
	case "transfer-in":
		return "fetches the zone"
	case "notify":
		return "signs NOTIFY"
	case "update-all":
		return "may change everything"
	case "update-rules":
		return "may change some records"
	}
	return u.Use
}

type TSIGKeys struct {
	Items []TSIGKey `json:"items"`
}

// UpdateRules is `GET /zones/{zone}/update-rules`.
type UpdateRules struct {
	Items      []UpdateRule `json:"items"`
	UpdateKeys []string     `json:"update_keys"`
	UpdateACL  []string     `json:"update_acl"`
	// Why rules cannot be added here.
	Refused *string `json:"refused"`
}

type UpdateRule struct {
	Text   string   `json:"text"`
	Grant  bool     `json:"grant"`
	Key    string   `json:"key"`
	Match  string   `json:"match"`
	Name   *string  `json:"name"`
	Types  []string `json:"types"`
	Source string   `json:"source"`
}

// UncheckedDomain is a domain whose DNSSEC the resolver does not check.
type UncheckedDomain struct {
	Domain string  `json:"domain"`
	Until  *int64  `json:"until"`
	Reason *string `json:"reason"`
	Source string  `json:"source"`
}

func (u UncheckedDomain) UntilText() string {
	if u.Until == nil {
		return "until removed"
	}
	return time.Unix(*u.Until, 0).Local().Format("2006-01-02 15:04")
}

type UncheckedDomains struct {
	Validation bool              `json:"validation"`
	Items      []UncheckedDomain `json:"items"`
}
