package architecture

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ads are not part of the storefront's business integrations. Guard both build
// variants, including code that a default (non-release) test build would omit.
func TestBackendHasNoAdvertisingGateway(t *testing.T) {
	root := filepath.Join(findRepositoryRoot(t), "internal")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, forbidden := range []string{"ads-gateway.dujiao-next.com", "/ad-events/impression", "/internal/modules/adproxy"} {
			if strings.Contains(string(data), forbidden) {
				t.Errorf("advertising egress must not be reintroduced: %s contains %q", path, forbidden)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Preserve protocol identifiers and Go imports, but never reinstate vendor
// contact links or a network client in the retired integrations.
func TestNoVendorLinksOrRemoteInstaller(t *testing.T) {
	repo := findRepositoryRoot(t)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			source := strings.ToLower(string(raw))
			for _, forbidden := range []string{"dujiao-next.com", "dujiaopay.com", "github.com/repos/dujiao-next", "https://github.com/dujiao-next", "t.me/dujiao", "telegram.me/dujiao"} {
				if strings.Contains(source, forbidden) {
					t.Errorf("vendor link %q reintroduced in %s", forbidden, rel)
				}
			}
			if strings.HasPrefix(rel, "internal/version/") || strings.HasPrefix(rel, "internal/selfupdate/") || strings.Contains(rel, "/gateway/dujiaopay/") || strings.Contains(rel, "/gateway/adapters/dujiaopay/") {
				for _, forbidden := range []string{`"net/http"`, `"net"`, `"net/rpc"`} {
					if strings.Contains(source, forbidden) {
						t.Errorf("network import %s in local-only component %s", forbidden, rel)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
