// 账号管理入口只接收生成的 Protobuf 消息，管理身份始终由服务端解析。
package service

import (
	"context"
	"errors"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// accountError 区分会话失效、管理资格失效和单个账号不可见。
func accountError(err error) error {
	switch {
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, accounts.ErrForbidden):
		return kerr.Forbidden("ACCOUNT_FORBIDDEN", "当前无用户管理权限")
	case errors.Is(err, accounts.ErrInvalid):
		return kerr.BadRequest("ACCOUNT_INVALID", "请核对账号、人员、初始口令和操作原因")
	case errors.Is(err, accounts.ErrConflict):
		return kerr.Conflict("ACCOUNT_CONFLICT", "登录名已占用、配置已变化或预览失效，请重新核对")
	case errors.Is(err, accounts.ErrLastAdmin):
		return kerr.Conflict("ACCOUNT_LAST_ADMIN", "操作会造成管理员空缺，请先完成有效交接")
	case errors.Is(err, accounts.ErrNotFound):
		return kerr.NotFound("ACCOUNT_NOT_FOUND", "账号不存在或不可访问")
	// 旧的单人办理路径统一用这一个原因，页面据此引导到提交核对。
	case errors.Is(err, accounts.ErrLinkReview):
		return kerr.Conflict("ACCOUNT_LINK_REVIEW", "账号和员工的对应要由另一位管理员核对，请改用提交核对")
	case errors.Is(err, accounts.ErrDirectory):
		return kerr.ServiceUnavailable("ACCOUNT_DIRECTORY", "人员核准目录暂不可用")
	default:
		return failure(err)
	}
}

// ListAccounts 分页及筛选均在获权企业与账套内进行。
func (s *Platform) ListAccounts(ctx context.Context, in *api.AccountFilter) (*api.AccountList, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	rows, total, err := s.accounts.List(ctx, a, accounts.Filter{Page: in.Page, PageSize: in.PageSize, Query: in.Query, Status: in.Status, RoleID: in.RoleId})
	if err != nil {
		return nil, accountError(err)
	}
	out := &api.AccountList{Total: total}
	for _, r := range rows {
		out.Items = append(out.Items, accounts.View(r))
	}
	return out, nil
}

// GetAccount 按稳定账号标识查询。
func (s *Platform) GetAccount(ctx context.Context, in *api.AccountRef) (*api.Account, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	row, err := s.accounts.Get(ctx, a, in.Id)
	if err != nil {
		return nil, accountError(err)
	}
	return accounts.View(row), nil
}

// ListAccountPeople 只传输核对候选人必需的姓名和识别键。
func (s *Platform) ListAccountPeople(ctx context.Context, in *api.AccountPeopleFilter) (*api.AccountPeople, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	people, total, err := s.accounts.People(ctx, a, accounts.PeopleFilter{Page: in.Page, PageSize: in.PageSize, Query: in.Query})
	if err != nil {
		return nil, accountError(err)
	}
	out := &api.AccountPeople{Total: total}
	for _, p := range people {
		out.Items = append(out.Items, &api.AccountPerson{PersonKey: p.PersonKey, Name: p.Name})
	}
	return out, nil
}

// PreviewAccount 加密口令与普通请求字段分开传递。
func (s *Platform) PreviewAccount(ctx context.Context, in *api.AccountChange) (*api.AccountImpact, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	// 只保留已接通的单一办理路径。
	if s.Workspace() && in.Action == "CREATE" {
		return nil, moved()
	}
	c := accounts.Change{ID: in.Id, Action: in.Action, RequestKey: in.RequestKey, ExpectedVersion: in.ExpectedVersion,
		Username: in.Username, Realname: in.Realname, PersonKey: in.PersonKey, Reason: in.Reason}
	v, ticket, err := s.accounts.Preview(ctx, a, c, in.Password)
	if err != nil {
		return nil, accountError(err)
	}
	return v.Result(ticket), nil
}

// ChangeAccount 对已退役的开户入口只回读原请求，身份和停启用沿用原核准流程。
func (s *Platform) ChangeAccount(ctx context.Context, in *api.AccountConfirm) (*api.AccountReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	c := accounts.Confirm{ID: in.Id, Action: in.Action, Ticket: in.Ticket, RequestKey: in.RequestKey}
	if s.Workspace() && c.Action == "CREATE" {
		r, found, readErr := s.accounts.Received(ctx, a, c)
		if readErr == nil && !found {
			return nil, moved()
		}
		return accountReceipt(r, readErr)
	}
	return accountReceipt(s.accounts.Change(ctx, a, c))
}

// accountReceipt 回查与首次受理使用相同的最小结果。
func accountReceipt(r accounts.Receipt, err error) (*api.AccountReceipt, error) {
	if err != nil {
		return nil, accountError(err)
	}
	return &api.AccountReceipt{Id: r.ID, Action: r.Action, Status: r.Status, Version: r.Version, Bound: r.Bound}, nil
}
