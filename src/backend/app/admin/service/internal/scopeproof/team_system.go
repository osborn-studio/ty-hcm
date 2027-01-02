package scopeproof

import (
	"context"

	crud "github.com/tx7do/go-crud/viewer"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// SystemTeamAt 后台核对已受理的办理指令时，按同一套规则读出企业名单和各人现有授权。
// 只用来查原办理人现在还有没有资格。后台没有登录人，本身不取得任何授权，带着登录身份的请求一律拒绝。
func SystemTeamAt(ctx context.Context, db *ent.Client, k Key) (Team, error) {
	if ctx == nil || db == nil || k.At.IsZero() || k.BookID <= 0 || k.TenantID == 0 || k.UserID != 0 || k.MembershipID != 0 || k.Choice != nil {
		return Team{}, roles.ErrForbidden
	}
	// 只接受定时任务建立的系统视图，网页和接口请求不能走这里。
	v, ok := crud.FromContext(ctx)
	if !ok || !v.IsSystemContext() || v.UserID() != 0 {
		return Team{}, roles.ErrForbidden
	}
	x := teamReader{reader: reader{ctx: viewer.NewSystemViewerContext(ctx), db: db, k: k}}
	if err := x.assemble(x.enterprise); err != nil {
		return Team{}, err
	}
	return x.out, nil
}

// enterprise 企业须正常且没有到期，到期时刻照常限制每个人的授权，再核账套。
func (x *teamReader) enterprise() error {
	row, err := x.db.Tenant.Query().Where(tenant.ID(x.k.TenantID), tenant.StatusEQ(tenant.StatusOn), tenant.DeletedAtIsNil(),
		tenant.Or(tenant.ExpiredAtIsNil(), tenant.ExpiredAtGT(x.k.At))).Select(tenant.FieldID, tenant.FieldExpiredAt).Only(x.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	if err != nil {
		return err
	}
	x.expiry = row.ExpiredAt
	return x.enabledBook()
}
