package config

import (
	"os"
	"testing"
)

func TestDatabaseDefaultRetainsExistingInstallation(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := defaultSQLiteDSN(); got != "./db/uuuaigc.db" {
		t.Fatalf("new install: %s", got)
	}
	if err := os.Mkdir("db", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"./db/dujiao.db", "./db/uuuaigc.db"} {
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if got := defaultSQLiteDSN(); got != "./db/dujiao.db" {
			t.Fatalf("existing install changed: %s", got)
		}
	}
}
