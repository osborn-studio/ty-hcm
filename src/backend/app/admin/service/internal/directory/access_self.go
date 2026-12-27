package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accesscase"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"
)

// SelfAccess 身份从已登录会话构建，严禁接受他人的账号标识。
type SelfAccess struct {
	DailySource DailySource    // 新版日名册仅从本次已锁事务重新查权和读取获准内容
	Files       *Store         // 已受理导入导出的后台任务使用同一主库
	Store       *roles.Store   // 锁和数据库时钟
	User        identity.Actor // 实际访问人
}

// run 失去选账资格时，已打开的页面也不能继续使用旧的授权。
func (s SelfAccess) run(ctx context.Context, fn func(context.Context, *accessCheck) error) error {
	a := s.User
	if !a.SelectionEnabled || a.Choice == nil || !a.ContextCurrent() {
		return ErrForbidden
	}
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, BookID: a.BookID, Choice: a.Choice, Epoch: a.Epoch}
	return s.Store.WithSubject(ctx, actor, func(ctx context.Context, tx *ent.Tx, now time.Time) error {
		if err := identity.RecheckBook(ctx, tx.Client(), a); err != nil {
			if errors.Is(err, identity.ErrBookForbidden) {
				return ErrForbidden
			}
			return err
		}
		// 锁内重新核实本人绑定及授权，不能沿用选账之前的访问范围。
		x := accessCheck{tx: tx, actor: actor}
		if err := x.self(ctx, now); err != nil {
			return err
		}
		return fn(ctx, &x)
	})
}

// self 对没有业务授权的管理员返回空清单，不自动获得访问资格。
func (x *accessCheck) self(ctx context.Context, now time.Time) error {
	a := x.actor
	cat, err := scopecatalog.Load(a.TenantID, a.BookID)
	if err != nil || cat.Version == "" {
		return err
	}
	people, err := x.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(a.UserID)), hcmpersonbinding.BoundAtLTE(now),
		hcmpersonbinding.EndedAtIsNil()).Limit(2).All(ctx)
	if err != nil || len(people) != 1 {
		return err
	}
	x.input = accesscase.Input{Person: people[0].PersonKey, Catalog: cat}
	k := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: now, BookID: a.BookID, Choice: a.Choice}
	return x.load(ctx, k)
}

// List 先逐条核验再计数，不返回无权内容或总量。
func (s SelfAccess) List(ctx context.Context) (*api.MyAccess, error) {
	out := &api.MyAccess{}
	err := s.run(ctx, func(_ context.Context, x *accessCheck) error {
		for _, c := range x.cases {
			if x.decide(c).Allowed {
				out.Cases = append(out.Cases, c.View())
			}
		}
		out.Total = int64(len(out.Cases))
		return nil
	})
	return out, err
}

// Use 真实访问即时核验，不能复用上次列表或模拟结果。
func (s SelfAccess) Use(ctx context.Context, id string) (*api.AccessResult, error) {
	var out *api.AccessResult
	err := s.run(ctx, func(ctx context.Context, x *accessCheck) error {
		c, err := x.find(id)
		if err != nil {
			return err
		}
		// 允许和拒绝都要留下本次判定，审计失败时不交付内容。
		d := x.decide(c)
		if err = x.audit(ctx, "ACCESS_USE", c, d); err != nil {
			return err
		}
		out = release(c, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, ErrForbidden
	}
	return out, nil
}

// release 授权下载仅返回核准文件正文，不接受客户端文件名或路径。
func release(c accesscase.Case, d *api.AccessDecision) *api.AccessResult {
	if !d.Allowed {
		return nil
	}
	out := &api.AccessResult{Decision: d}
	if c.Filename != "" {
		out.Filename, out.Content = c.Filename, []byte(c.Text)
	} else {
		out.Text = c.Text
	}
	return out
}
