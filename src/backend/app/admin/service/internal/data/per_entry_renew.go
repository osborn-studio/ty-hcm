// 账号升代时，仍有效的入职入口跟着升到同一代，已取消单的到期任务一起改绑。
package data

import (
	"context"
	"strconv"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// KeepEntries 在账号升代之前调用，只带上和账号现在同一代的入口。早已对不上的不因此恢复。
func KeepEntries(ctx context.Context, tx *ent.Tx, tenant int64, users []int64) error {
	_, err := RenewEntries(ctx, tx, e.TenantID(tenant), e.UserIDIn(users...), func(s *sql.Selector) {
		account := sql.Table(epoch.Table)
		match := sql.Select(account.C(epoch.FieldID)).From(account)
		match.Where(sql.And(sql.ColumnsEQ(account.C(epoch.FieldID), s.C(e.FieldUserID)),
			sql.ColumnsEQ(account.C(epoch.FieldVersion), s.C(e.FieldEpoch))))
		s.Where(sql.Exists(match))
	})
	return err
}

// RenewEntries 选中的入口同升一代，返回升代的入口数。调用方已经锁住这些账号。
func RenewEntries(ctx context.Context, tx *ent.Tx, scope ...predicate.HcmPerEntryAccess) (int, error) {
	// 升代后原来的筛选条件就不成立了，所以先取出再按编号改。
	rows, err := tx.HcmPerEntryAccess.Query().Where(append(scope, e.StateNEQ("INVALID"))...).Order(ent.Asc(e.FieldID)).ForUpdate().All(ctx)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	n, err := tx.HcmPerEntryAccess.Update().Where(e.IDIn(ids...)).AddEpoch(1).AddVersion(1).Save(ctx)
	if err != nil {
		return n, err
	}
	return n, moveExpiry(ctx, tx, rows)
}

// moveExpiry 到期任务核对的是入口版本和账号代次，入口升代后要改绑，否则到期收不回。
func moveExpiry(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerEntryAccess) error {
	old, next := []string{}, map[string]string{}
	for _, r := range rows {
		if r.State != "CANCELLED" {
			continue
		}
		moved := *r
		moved.Version, moved.Epoch = r.Version+1, r.Epoch+1
		old, next[strconv.FormatInt(r.ID, 10)] = append(old, expiryDigest(r)), expiryDigest(&moved)
	}
	if len(old) == 0 {
		return nil
	}
	// 只改升代前仍对得上的任务，原来就对不上的不恢复。
	return tx.HcmPerDelivery.Update().Where(d.Kind("ENTRY_EXPIRY"), d.State("PENDING"), d.PayloadDigestIn(old...)).AddVersion(1).
		Modify(func(u *sql.UpdateBuilder) { u.Set(d.FieldPayloadDigest, expiryCase(next)) }).Exec(ctx)
}

// expiryCase 按入口编号取各自的新校验值，值全部通过参数绑定。
func expiryCase(next map[string]string) sql.Querier {
	return sql.ExprFunc(func(b *sql.Builder) {
		b.WriteString("CASE ").Ident(d.FieldTargetRef)
		for ref, digest := range next {
			b.WriteString(" WHEN ").Arg(ref).WriteString(" THEN ").Arg(digest)
		}
		// 条件已限定在这些任务内，其余保持原值。
		b.WriteString(" ELSE ").Ident(d.FieldPayloadDigest).WriteString(" END")
	})
}
