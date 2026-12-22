package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/directgrant"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// accessAdmin 只管理当前账套的单个目标，使用经办者本人的会话。
type accessAdmin struct {
	roles.Editor                             // 企业控制版本与锁内时刻
	user         UserEditor                  // 令牌复验
	id           uint32                      // 目标账号
	target       accounts.Row                // 企业内已核身份
	grants       directgrant.Context         // 直授权限边界
	action       func(context.Context) error // 业务步骤
}

// run 复用企业账号锁，提交与预演都重新取同一组锁。
func (x *accessAdmin) run(ctx context.Context, write bool, fn func(context.Context) error) error {
	if x.id == 0 {
		return ErrInvalid
	}
	x.action = fn
	op := roles.AccountOperation{TargetID: x.id, Write: write, Run: x.begin}
	return x.user.Access.WithAccounts(ctx, x.user.Actor, op)
}

// begin 目录权限、企业资格和已选账套都不得由目标用户代替经办人提供。
func (x *accessAdmin) begin(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	x.Editor = roles.Editor{Tx: tx, Actor: x.user.Actor, AccountSnapshot: s}
	_, err := tx.Tenant.Query().Where(tenant.ID(x.Actor.TenantID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	c := &command{kind: "user", op: Operation{ID: x.id}}
	if err = x.user.authority(ctx, tx, c, true); err != nil {
		return err
	}
	if x.target, err = editorRow(ctx, x.Editor, x.id); err != nil {
		return err
	}
	if x.target.PersonKey == "" || x.target.BindingID <= 0 || x.target.Status != "NORMAL" {
		return ErrForbidden
	}
	if err = x.catalog(ctx); err != nil {
		return err
	}
	return x.action(ctx)
}

// catalog 当前企业、账套、组织和自然人都参与候选裁剪。
func (x *accessAdmin) catalog(ctx context.Context) error {
	a := x.Actor
	cat, err := scopecatalog.Load(a.TenantID, a.BookID)
	if err != nil {
		return err
	}
	if err = x.manager(ctx, cat.ManagerKey(a.UserID)); err != nil {
		return err
	}
	book, err := x.Tx.HcmBook.Query().Where(hcmbook.TenantID(int64(a.TenantID)), hcmbook.ID(a.BookID)).Only(ctx)
	if err != nil {
		return err
	}
	q := orgscope.Query{TenantID: a.TenantID, Books: []int64{a.BookID}, At: x.Now}
	orgs, err := orgscope.Load(ctx, x.Tx.Client(), q)
	if err != nil {
		return err
	}
	x.grants = directgrant.Context{Actor: a, Target: int64(x.id), Membership: int64(x.target.MembershipID), Binding: x.target.BindingID,
		Now: x.Now, Catalog: orgs.Catalog(cat), Orgs: orgs, Zone: book.TimeZone}
	return nil
}

// manager 独立核准的管理员如已绑定人员，实际身份还须与审批相符。
func (x *accessAdmin) manager(ctx context.Context, key string) error {
	if key == "" {
		return ErrForbidden
	}
	rows, err := x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.Actor.UserID)), hcmpersonbinding.EndedAtIsNil()).Limit(2).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > 1 || len(rows) == 1 && (rows[0].PersonKey != key || rows[0].BoundAt.After(x.Now)) {
		return ErrForbidden
	}
	return nil
}

// records 历史限定到当前有效的人员关联，不能把上一位人员的授权带到新身份。
func (x *accessAdmin) records(ctx context.Context) error {
	g := &x.grants
	rows, err := x.Tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(int64(x.Actor.TenantID)), hcmdirectgrant.BookID(x.Actor.BookID),
		hcmdirectgrant.UserID(g.Target), hcmdirectgrant.BindingID(g.Binding), hcmdirectgrant.MembershipID(g.Membership)).
		Order(ent.Desc(hcmdirectgrant.FieldID)).All(ctx)
	g.Records = rows
	return err
}

// revision 绑定目录、账号、有效身份和原件状态，时钟跨过生效边界也需重取。
func (x *accessAdmin) revision(p *api.AccessPanel) string {
	return orgDigest("direct", x.Actor.BookID, x.Guard, x.target, x.grants.Catalog, p.Direct, p.Current, p.TimeZone)
}

// errDirectTrial 区分正常预览回滚和事务失败。
var errDirectTrial = errors.New("回滚直授预演")
