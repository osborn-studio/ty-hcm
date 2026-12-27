// 临时件写入与后续清理共用企业级咨询锁，避免在另一个事务中删除正在追加的分块。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// PartLock 以企业键的事务级咨询锁覆盖整个回调，未装配时拒绝上传。
func PartLock(db *ent.Client) func(context.Context, int64, func(context.Context) error) error {
	return func(ctx context.Context, tenant int64, run func(context.Context) error) error {
		if db == nil || tenant <= 0 || run == nil {
			return errSecret
		}
		tx, err := db.Tx(ctx)
		if err != nil {
			return err
		}
		defer cleanup.Finish(tx.Rollback)
		if err = partFence(ctx, tx, tenant); err != nil {
			return err
		}
		// 回调自行提交业务事务，本事务只持有删除互斥，结束即释放。
		if err = run(ctx); err != nil {
			return err
		}
		return tx.Rollback()
	}
}

// partFence 空表也取得同一把事务级咨询锁，写入和后续清理互斥。
func partFence(ctx context.Context, tx *ent.Tx, tenant int64) error {
	var held []struct{ Held string }
	return tx.HcmPerPart.Query().Modify(func(q *sql.Selector) {
		q.Select().From(sql.Select().AppendSelectExpr(sql.Raw("1")).As("scope"))
		q.AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("pg_advisory_xact_lock(hashtextextended(current_schema() || '/per_parts/' || ").Arg(tenant).
				WriteString("::text, 756044))::text")
		}), "held")
	}).Scan(ctx, &held)
}
