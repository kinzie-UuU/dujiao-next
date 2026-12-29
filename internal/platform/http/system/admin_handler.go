package systemhttp

import (
	"context"
	"time"

	ginutil "github.com/dujiao-next/internal/platform/http/ginutil"

	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/version"

	"github.com/gin-gonic/gin"
)

// ReleaseChecker 系统版本检测端口。
type ReleaseChecker interface {
	CheckLatestRelease(ctx context.Context) (*version.CheckResult, error)
}

type defaultReleaseChecker struct{}

func (defaultReleaseChecker) CheckLatestRelease(ctx context.Context) (*version.CheckResult, error) {
	return version.CheckLatestRelease(ctx)
}

// AdminHandler 处理后台系统信息请求。
type AdminHandler struct {
	releases ReleaseChecker
}

func NewAdminHandler(releases ReleaseChecker) *AdminHandler {
	if releases == nil {
		releases = defaultReleaseChecker{}
	}
	return &AdminHandler{
		releases: releases,
	}
}

// CheckSystemUpdate 返回本地版本信息
// GET /api/v1/admin/system/version/check
func (h *AdminHandler) CheckSystemUpdate(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()

	result, err := h.releases.CheckLatestRelease(ctx)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.update_check_failed", err)
		return
	}

	response.Success(c, result)
}
