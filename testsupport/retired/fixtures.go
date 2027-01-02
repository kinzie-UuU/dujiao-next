// Package retired provides test-only identifiers for negative network,
// migration and header checks. Never import it from application code.
package retired

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
)

// Both clients and the Go suites use the single original attribution.
// The independent pin covers the historical one-line specimen including LF.
//
//go:embed NOTICE.md
var notice string

func originalName() string {
	name, prefix := strings.CutPrefix(notice, "UuUAiGC is based on the work of the original ")
	name, suffix := strings.CutSuffix(name, " authors and contributors.\n")
	if !prefix || !suffix || fmt.Sprintf("%x", sha256.Sum256([]byte(name+"\n"))) != "d94a0a91072e9968f8e60b29f212205012fac332fa44d6ef12dbbc8fd7b8a338" {
		panic("unreviewed attribution fixture")
	}
	return name
}

var (
	Brand        = originalName()
	HeaderPrefix = Brand + "-"
	Protocol     = strings.ToLower(Brand)
	Namespace    = strings.TrimSuffix(Protocol, "-next")
	Project      = Protocol
	SiteHost     = Project + ".com"
	Payment      = Namespace + "pay"
	PayHost      = Payment + ".com"
	MirrorHost   = Namespace + ".ymd.cc"
	APIHost      = Namespace + "-api.ymd.cc"
	Contact      = Namespace + "ka"
	Channel      = Namespace + "next_official"
	ContactHost  = Contact + ".com"
	CompactHost  = strings.Replace(SiteHost, "-", "", 1)
)

// DNSHosts returns the complete fixture set for the offline DNS rule compiler.
// Its members must also match the independent application policy.
func DNSHosts() []string {
	return []string{SiteHost, CompactHost, ContactHost, PayHost, MirrorHost, APIHost}
}
