package server

import (
	"context"
	"os"
	"strings"

	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/tx7do/go-crud/viewer"

	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	identityV1 "go-wind-admin/api/gen/go/identity/service/v1"

	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
)

const authEnabledEnv = "AUTH_ENABLED"

// isAuthEnabled 默认返回 true（fail-closed 安全默认，P1-1）。
// 仅当显式设置 AUTH_ENABLED=false 时才关闭鉴权、走开发 bypass（devAuthMiddleware）。
// 未设置该变量即视为鉴权开启；docker-compose 与 dev-run.bat 现仍显式设 true，行为不变。
func isAuthEnabled() bool {
	// 去空白后大小写不敏感比对 "false"：只有显式 false 才禁用鉴权，其余（含未设置）一律启用
	return !strings.EqualFold(strings.TrimSpace(os.Getenv(authEnabledEnv)), "false")
}

func devAuthMiddleware() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			mockPayload := &authenticationV1.UserTokenPayload{
				UserId:   1,
				Username: ptrString(""),
			}

			ctx = auth.NewContext(ctx, mockPayload)

			userViewer := appViewer.NewUserViewer(
				1, 0, 0, "",
				identityV1.DataScope_ALL,
			)
			ctx = viewer.WithContext(ctx, userViewer)

			return handler(ctx, req)
		}
	}
}

func ptrString(s string) *string { return &s }
