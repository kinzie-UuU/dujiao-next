// Package retired provides test-only identifiers for negative network,
// migration and header checks. Never import it from application code.
package retired

const (
	Brand        = "Dujiao-Next"
	HeaderPrefix = Brand + "-"
	Namespace    = "dujiao"
	Protocol     = Namespace + "-next"
	Project      = Protocol
	SiteHost     = Project + ".com"
	Payment      = Namespace + "pay"
	PayHost      = Payment + ".com"
	MirrorHost   = Namespace + ".ymd.cc"
	APIHost      = Namespace + "-api.ymd.cc"
	Contact      = Namespace + "ka"
	Channel      = Namespace + "next_official"
)
