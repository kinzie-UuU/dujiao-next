package config

import (
	"os"
	"testing"

	"github.com/spf13/viper"

	"uuuaigc.com/api/testsupport/retired"
)

func TestDatabaseDefaultRetainsExistingInstallation(t *testing.T) {
	const legacyPath = "db/" + retired.Namespace + ".db"
	t.Chdir(t.TempDir())
	check := func(ok bool) {
		t.Helper()
		path, err := defaultSQLiteDSN()
		if ok && (err != nil || path != "./db/uuuaigc.db") || !ok && (err == nil || path != "") {
			t.Fatalf("unexpected database selection: %q %v", path, err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	must(os.Mkdir("db", 0700))
	check(true)
	must(os.WriteFile(legacyPath, []byte("old"), 0600))
	check(false)
	must(os.WriteFile("db/uuuaigc.db", []byte("existing"), 0600))
	check(false)
	must(os.Remove(legacyPath))
	check(true)
	must(os.WriteFile("db/uuuaigc.db-wal", nil, 0600))
	check(true)
	must(os.Remove("db/uuuaigc.db"))
	check(false)
	must(os.Symlink("missing", "db/uuuaigc.db"))
	check(false)
	must(os.Remove("db/uuuaigc.db"))
	must(os.WriteFile("db/uuuaigc.db", nil, 0600))
	check(false)
	must(os.Rename("db", "other"))
	must(os.Symlink("other", "db"))
	check(false)
}
func TestExplicitDatabaseAndIssuerTakePrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	viper.Reset()
	t.Cleanup(viper.Reset)
	if err := os.WriteFile("db", nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "./custom.db")
	t.Setenv("APP_TOTP_ISSUER", "custom")
	cfg := Load()
	if cfg.Database.DSN != "./custom.db" || cfg.App.TOTPIssuer != "custom" {
		t.Fatal("explicit configuration was lost")
	}
}
