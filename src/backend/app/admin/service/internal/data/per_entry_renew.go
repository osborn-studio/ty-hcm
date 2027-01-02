// 账号升代时，仍有效的入职入口跟着升到同一代，本人重新登录后可以接着办。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// KeepEntries 在账号升代之前调用，只带上和账号现在同一代的入口。早已对不上的不因此恢复。
// 版本和代次同加一，已取消单的到期任务据此仍认得原入口，见 expiryDigest。
func KeepEntries(ctx context.Context, tx *ent.Tx, tenant int64, users []int64) error {
	return tx.HcmPerEntryAccess.Update().Where(e.TenantID(tenant), e.UserIDIn(users...), e.StateNEQ("INVALID"), func(s *sql.Selector) {
		account := sql.Table(epoch.Table)
		match := sql.Select(account.C(epoch.FieldID)).From(account)
		match.Where(sql.And(sql.ColumnsEQ(account.C(epoch.FieldID), s.C(e.FieldUserID)),
			sql.ColumnsEQ(account.C(epoch.FieldVersion), s.C(e.FieldEpoch))))
		s.Where(sql.Exists(match))
	}).AddEpoch(1).AddVersion(1).Exec(ctx)
}
