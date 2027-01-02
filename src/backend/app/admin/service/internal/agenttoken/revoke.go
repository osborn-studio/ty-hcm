// 撤销令牌。本人和管理员用同一段，区别只在办理人、账套和原因。
package agenttoken

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmagenttoken"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Removal 一次撤销。
type Removal struct {
	Action   string // 动作名
	TenantID uint32 // 企业
	UserID   uint32 // 令牌属于哪个账号
	ID       int64  // 令牌编号
	BookID   int64  // 管理员当时所在账套，本人办理时为零
	Who      Actor  // 办理人
	Reason   string // 管理员填写的原因，本人办理时为空
	Request  string // 页面给的编号，防重复提交
}

// entry 换成业务记录，同一个编号的内容按它比较。
func (r Removal) entry() entry {
	e := entry{tenant: int64(r.TenantID), who: r.Who, action: r.Action, request: r.Request,
		detail: detail{TokenID: r.ID, UserID: int64(r.UserID), Reason: r.Reason}}
	if r.BookID > 0 {
		e.book = &r.BookID
	}
	return e
}

// Remove 在调用方事务内撤销。已经撤销过的不再改动，也不再写记录。
func (s *Service) Remove(ctx context.Context, tx *ent.Tx, r Removal) error {
	if !requestForm.MatchString(r.Request) || r.ID < 1 {
		return ErrInvalid
	}
	// 还没有令牌表时，什么都不存在。
	if !s.Installed {
		return ErrMissing
	}
	e := r.entry()
	if done, err := repeated(ctx, tx, e); done || err != nil {
		return err
	}
	changed, err := s.revoke(ctx, tx, r)
	if err != nil || !changed {
		return err
	}
	return write(ctx, tx, e)
}

// revoke 改动令牌本身，返回这次有没有改到。
func (s *Service) revoke(ctx context.Context, tx *ent.Tx, r Removal) (bool, error) {
	found, err := tx.HcmAgentToken.Query().Where(t.ID(r.ID), t.TenantID(int64(r.TenantID)), t.UserID(int64(r.UserID))).Exist(ctx)
	if err != nil {
		return false, err
	}
	// 不存在和属于别人说法相同。
	if !found {
		return false, ErrMissing
	}
	q := tx.HcmAgentToken.Update().Where(t.ID(r.ID), t.RevokedAtIsNil()).SetRevokedAt(s.Now().UTC()).SetRevokedBy(int64(r.Who.UserID))
	if r.Reason != "" {
		q.SetRevokeReason(r.Reason)
	}
	// 两个页面同时撤销时，只有一个改到，也只写一条记录。
	n, err := q.Save(ctx)
	return n > 0, err
}

// Mine 本人的清单。总开关关闭时照常可用。
func (s *Service) Mine(ctx context.Context, token string) ([]Item, error) {
	return identity.WithAgentHolder(ctx, s.auth, token, func(ctx context.Context, db *ent.Client, h identity.AgentHolder) ([]Item, error) {
		return s.list(ctx, db, owner{tenant: h.Key.TenantID, user: h.Key.UserID, key: h.Key})
	})
}

// Of 管理员查看指定账号的清单。调用方已经核过权限和目标。
func (s *Service) Of(ctx context.Context, tx *ent.Tx, tenantID, userID uint32) ([]Item, error) {
	key, _, err := s.auth.AgentKeyOf(ctx, tx.Client(), tenantID, userID)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, tx.Client(), owner{tenant: tenantID, user: userID, key: key})
}

// RemoveMine 本人撤销自己的一个登录。
func (s *Service) RemoveMine(ctx context.Context, token string, id int64, request string) error {
	key, err := identity.WithAgentHolder(ctx, s.auth, token, func(_ context.Context, _ *ent.Client, h identity.AgentHolder) (identity.AgentKey, error) {
		return h.Key, nil
	})
	if err != nil {
		return err
	}
	r := Removal{Action: ActionRevokeSelf, TenantID: key.TenantID, UserID: key.UserID, ID: id, Request: request,
		Who: Actor{UserID: key.UserID, MemberID: key.MemberID, Epoch: key.Epoch}}
	ctx = viewer.NewSystemViewerContext(ctx)
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error { return s.Remove(ctx, tx, r) }).Err
}
