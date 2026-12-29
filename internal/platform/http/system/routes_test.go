package systemhttp

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSystemRoutesOnlyExposeInstalledVersion(t *testing.T) {
	r := gin.New()
	RegisterAdminRoutes(r.Group("/admin"), NewAdminHandler(nil))
	routes := r.Routes()
	if len(routes) != 1 || routes[0].Method != http.MethodGet || routes[0].Path != "/admin/system/version/check" {
		t.Fatalf("system routes must remain read-only: %+v", routes)
	}
}
