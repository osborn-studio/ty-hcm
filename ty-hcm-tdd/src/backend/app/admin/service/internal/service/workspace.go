// 整合模式的导航和兼容行为。原版与纯目录仍依照各自的发布约定运行。
package service

import (
	"context"
	"slices"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/identity"
)

// Workspace 只在明确启用整合的服务进程中开放已核验的 HR 能力。
func (s *Platform) Workspace() bool {
	return s.directory != nil && s.directory.Enabled && s.directory.Workspace
}

// directoryCodes 标识入口与动作分离。管理资格来自原有服务端身份核准。
func (s *Platform) directoryCodes(ctx context.Context, a identity.Actor) ([]string, error) {
	codes, err := s.directory.Access(ctx, a)
	if err != nil || !s.Workspace() {
		return codes, err
	}
	codes = append(codes, "hcm:directory:workspace")
	if a.SelectionEnabled {
		codes = append(codes, "hcm:books:enabled")
		if !a.ContextCurrent() {
			codes = append(codes, "hcm:books:required")
		}
	}
	if a.Admin {
		codes = append(codes, "hcm:role:read", "hcm:role:manage", "hcm:account:read", "hcm:account:manage")
	}
	return codes, nil
}

// navigation 所有整合会话都保留本人的范围入口，禁止旧页面独立办理。
func (s *Platform) navigation(codes []string) *api.Route {
	root := directoryMenu(codes)
	if !s.Workspace() {
		return root
	}
	// 没有任何目录访问权时首页为本人的工作台。
	if root.Redirect == "/app/welcome" {
		root.Children = nil
	}
	desk := &api.Route{Name: "WorkspaceHome", Path: "/app/workbench", Component: "/app/workbench/index",
		Meta: &api.RouteMeta{Title: "工作台", Icon: "lucide:layout-dashboard"}}
	root.Children = append(root.Children, desk)
	root.Redirect = root.Children[0].Path
	return booksRoute(root, codes)
}

// booksRoute 等待选择时不向前端下发尚未获准的业务入口。
func booksRoute(root *api.Route, codes []string) *api.Route {
	if !slices.Contains(codes, "hcm:books:enabled") {
		return root
	}
	entry := &api.Route{Name: "EnterpriseBooks", Path: "/app/books", Component: "/app/books/index", Meta: &api.RouteMeta{Title: "账套管理", Icon: "lucide:book-open"}}
	root.Children = append(root.Children, entry)
	if slices.Contains(codes, "hcm:books:required") {
		root.Redirect = entry.Path
		root.Children = []*api.Route{entry}
	}
	return root
}

// moved 在完成原管理资格检查后反馈迁移，禁止转发旧请求体或绕过原有事务。
func moved() error {
	return kerr.New(410, "OPERATION_MOVED", "此操作已迁移，请在组织与权限中的用户管理或角色管理重新办理")
}
