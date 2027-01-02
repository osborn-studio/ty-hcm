// 「我的资料」菜单：接口处理文件加入之前始终不出现，避免员工点到还没做好的页面。
package service

import (
	"context"
	"errors"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
)

// profileEndpoint 由本人资料接口的处理文件实现，平台带有这个标记才算接口可用。
type profileEndpoint interface {
	// profileServed 不做任何事，只表示接口处理方法已经随本次构建发布。
	profileServed()
}

// profileMenuOpen 本次构建带有接口且当前运行模式注册了人事入口，两项都满足才算可用。
func profileMenuOpen(platform any, registered bool) bool {
	_, ok := platform.(profileEndpoint)
	return ok && registered
}

// profileOpen 人事入口只在选账模式注册，其他模式显示菜单会点到不存在的地址。
func (s *Platform) profileOpen() bool {
	return profileMenuOpen(s, s.BooksEnabled())
}

// profileRoute 固定的本人资料入口。
func profileRoute() *api.Route {
	return pageRoute("MyProfile", "/app/my-profile", "我的资料")
}

// addSelfMenus 普通会话追加本人入口，没有关联档案时由页面说明，不靠隐藏菜单表达。
func addSelfMenus(root, mine *api.Route, entries int, open bool) {
	if entries > 0 {
		root.Children = append(root.Children, mine)
	}
	if open {
		root.Children = append(root.Children, profileRoute())
	}
}

// entrySelfMenus 专用会话只列出本人此刻能打开的入口。
func entrySelfMenus(mine *api.Route, entries int, ready bool) []*api.Route {
	var rows []*api.Route
	if entries > 0 {
		rows = append(rows, mine)
	}
	// 待入职期间不显示本人资料，正式入职后才追加。
	if ready {
		rows = append(rows, profileRoute())
	}
	return rows
}

// entryMenu 专用会话的菜单，denied 是普通身份被拒绝的原因，没有任何入口时原样返回。
func (s *Platform) entryMenu(ctx context.Context, mine *api.Route, entries int, denied error) (*api.Routes, error) {
	ready, err := s.entryProfileReady(ctx)
	if err != nil {
		return nil, personnelFailure(err)
	}
	return entryOnlyMenu(entrySelfMenus(mine, entries, ready), denied)
}

// entryProfileReady 接口不可用时不查库；会话无效按没有入口处理，数据库故障照常报错。
func (s *Platform) entryProfileReady(ctx context.Context) (bool, error) {
	if !s.profileOpen() {
		return false, nil
	}
	ready, err := directory.DedicatedProfile(ctx, s.auth, token(ctx))
	if errors.Is(err, identity.ErrUnauthenticated) {
		return false, nil
	}
	return ready, err
}

// profileFirst 既没有账套、也没有待开账套的人登录后先看本人资料，业务权限不变。
func (s *Platform) profileFirst(ctx context.Context, a identity.Actor) (bool, error) {
	// 账套被收回的人仍回选账页，由页面说明变化。
	if !s.profileOpen() || !a.SelectionEnabled || len(a.Books) > 0 || a.MustReselect {
		return false, nil
	}
	rows, err := s.directory.Books.Options(ctx, a)
	if err != nil {
		return false, bookFailure(err)
	}
	return len(rows) == 0, nil
}
