// 用户管理中的飞书绑定：查看状态和解绑。沿用用户管理现有权限，不能替人绑定。
package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 权限沿用用户目录，不新增权限码。
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// feishuReasonLimit 解绑原因的最多字数。
const feishuReasonLimit = 500

// ReadFeishuLink 查看指定账号是否绑定。不返回飞书编号和飞书姓名。
func (s *Platform) ReadFeishuLink(ctx context.Context, in *api.FeishuLinkQuery) (*api.FeishuLinkView, error) {
	return runFeishu(ctx, s, "read-admin", func() (*api.FeishuLinkView, error) {
		out := &api.FeishuLinkView{}
		err := s.manageFeishu(ctx, accountTarget{userID: in.GetUserId()}, func(ctx context.Context, tx *ent.Tx, _ identity.Actor) error {
			bound, found, err := s.Feishu.Links.View(ctx, tx, in.GetUserId())
			// 没有绑定时返回空状态。
			if err != nil || !found {
				return err
			}
			out.Linked, out.LinkId = true, bound.ID
			if bound.At != nil {
				out.LinkedAt = bound.At.UTC().Format(time.RFC3339)
			}
			return nil
		})
		return out, err
	})
}

// UnbindFeishuLink 管理员填写原因后解绑，来自该绑定的登录立即失效，口令登录不受影响。
func (s *Platform) UnbindFeishuLink(ctx context.Context, in *api.FeishuLinkRemoval) (*api.FeishuLinkView, error) {
	return runFeishu(ctx, s, "unbind-admin", func() (*api.FeishuLinkView, error) {
		reason := strings.TrimSpace(in.GetReason())
		target := accountTarget{userID: in.GetUserId(), write: true}
		err := s.manageFeishu(ctx, target, func(ctx context.Context, tx *ent.Tx, a identity.Actor) error {
			// 先核权限再看内容，没有权限的人得到的总是无权限。
			if reason == "" || utf8.RuneCountInString(reason) > feishuReasonLimit {
				return errFeishuReason
			}
			if in.GetLinkId() == 0 {
				return feishu.ErrInvalid
			}
			return s.Feishu.Links.Remove(ctx, tx, feishu.Removal{Action: feishu.ActionUnbindAdmin, UserID: in.GetUserId(), LinkID: in.GetLinkId(),
				BookID: a.BookID, Reason: reason, Who: feishu.Actor{UserID: a.UserID, MemberID: a.MembershipID, Epoch: a.Epoch}})
		})
		return &api.FeishuLinkView{}, err
	})
}

// accountTarget 被查看或办理的账号。
type accountTarget struct {
	userID uint32 // 账号编号。
	write  bool   // 是否要维护权限。
	look   bool   // 只看不改，不占排他锁。
}

// accountWork 锁内核权以后执行的操作。
type accountWork func(context.Context, *ent.Tx, identity.Actor) error

// manageFeishu 绑定只属于配置的企业，其他企业的管理员不能操作。
func (s *Platform) manageFeishu(ctx context.Context, target accountTarget, run accountWork) error {
	m, err := s.accountManager(ctx)
	if err != nil {
		return err
	}
	if m.login.TenantID != s.Feishu.TenantID() {
		return roles.ErrForbidden
	}
	return s.manageAccount(ctx, m, target, run)
}

// manageAccount 与用户管理相同：先核共同管理资格，再在账号锁内核对权限和目标，最后才执行。
func (s *Platform) manageAccount(ctx context.Context, m accountManager, target accountTarget, run accountWork) error {
	op := roles.AccountOperation{TargetID: target.userID, Write: target.write && !target.look}
	op.Run = func(ctx context.Context, tx *ent.Tx, at roles.AccountSnapshot) error {
		ctx = viewer.NewSystemViewerContext(ctx)
		// 撤权和看不到的账号都在锁内发现。
		if err := m.admit(ctx, tx, at, target); err != nil {
			return err
		}
		return run(ctx, tx, m.login)
	}
	return s.roles.WithAccounts(ctx, m.actor, op)
}

// accountManager 当前办理的管理员。
type accountManager struct {
	actor roles.Actor    // 账号事务使用的身份，要求共同管理资格。
	login identity.Actor // 目录权限使用的身份。
}

// accountManager 从当前登录取管理员，飞书绑定和 AI 工具登录共用。
func (s *Platform) accountManager(ctx context.Context) (accountManager, error) {
	actor, err := s.enterpriseActor(ctx)
	if err != nil {
		return accountManager{}, err
	}
	login, err := s.auth.Resolve(ctx, token(ctx))
	return accountManager{actor: actor, login: login}, err
}

// admit 按当前角色重新核对用户目录权限，再按用户管理列表的同一范围核对目标，看不到的按不存在处理。
func (m accountManager) admit(ctx context.Context, tx *ent.Tx, at roles.AccountSnapshot, target accountTarget) error {
	codes, err := directory.Codes(ctx, tx.Client(), m.login)
	if err != nil {
		return err
	}
	if !directory.Allowed(codes, "user", target.write) {
		return roles.ErrForbidden
	}
	scope := accountdirectory.Scope{TenantID: m.actor.TenantID, BookID: m.actor.BookID, At: at.Now, Shared: m.actor.RequireShared}
	_, err = accountdirectory.One(ctx, tx.Client(), scope, target.userID)
	return err
}
