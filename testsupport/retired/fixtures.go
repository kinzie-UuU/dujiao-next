// Package retired provides test-only identifiers for negative network,
// migration and header checks. Never import it from application code.
package retired

import (
	_ "embed"
	"strings"
)

// Both web clients and the Go suites read the same historical specimen.
//
//go:embed brand.txt
var originalName string

var (
	Brand        = strings.TrimSpace(originalName)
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
