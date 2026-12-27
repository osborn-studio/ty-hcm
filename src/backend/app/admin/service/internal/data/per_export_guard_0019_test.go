// 只用合成手机验证批量查阅的次数、部分失效和原事务退出时的清除。
package data

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// exportClock19 给一份用途设置独立的计期结果，其余份额仍可见。
type exportClock19 struct {
	id    int64         // 模拟无法确定用途的行。
	state PurgeDecision // 零表示漏判。
}

// Classify 按请求中实际用途的版本出具结论。
func (c exportClock19) Classify(ctx context.Context, tx *ent.Tx, uses []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	out, err := clock56(PurgeKeep).Classify(ctx, tx, uses)
	for k := range out {
		if k.ID == c.id {
			if c.state == 0 {
				delete(out, k)
			} else {
				out[k] = c.state
			}
		}
	}
	return out, err
}

// TestPER0019ExportClock 清除方尚未封闭或漏判一行，既不能放出旧值，也不能阻断其他获权行。
func TestPER0019ExportClock(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	use := tx.HcmPerRetention.Query().Where(u.SecretID(f.rows[0].Ref.ID)).OnlyX(f.ctx)
	for _, state := range []PurgeDecision{PurgeExpired, PurgePending, 0} {
		f.repo.Uses.Clock = exportClock19{use.ID, state}
		f.expectRows(t, tx, false, true)
	}
}

// countExport19 只统计真实的查询，不改事务、查询条件和查询结果。
func countExport19(n *int) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			*n++
			return next.Query(ctx, q)
		})
	})
}

// TestPER0019ExportQueries 同批同人多行时三类资料各只查一次，授权一次，汇总和正文随原事务回滚。
func TestPER0019ExportQueries(t *testing.T) {
	f := phones19(t)
	db := f.repo.DB
	var profile, secret, use int
	db.HcmPerProfile.Intercept(countExport19(&profile))
	db.HcmPerSecret.Intercept(countExport19(&secret))
	db.HcmPerRetention.Intercept(countExport19(&use))
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	f.repo.DB = nil
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, slices.Repeat(f.rows, 32))
	if err != nil || len(out) != 64 || f.checks != 1 || profile != 1 || secret != 1 || use != 1 || tx.HcmEvent.Query().CountX(f.ctx) != 1 {
		t.Fatal("批量授权、查询或汇总次数错误")
	}
	// 也检查已经借出的字节切片，不能只断开外层引用。
	v := out[63].Bytes()
	if !bytes.Equal(v, []byte("00000001012")) || tx.Rollback() != nil || !bytes.Equal(v, make([]byte, len(v))) || db.HcmEvent.Query().ExistX(f.ctx) {
		t.Fatal("没有在原事务内读取或未随回滚清空")
	}
}

// TestPER0019ExportExpiry 读取时有效而提交时已过截止，原事务不能提交。
func TestPER0019ExportExpiry(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	due := time.Now().UTC().Add(2 * time.Second).Truncate(time.Microsecond)
	tx.HcmPerRetention.Update().Where(u.SecretID(f.rows[0].Ref.ID)).SetDueAt(due).ExecX(f.ctx)
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if err != nil || len(out) != 2 || len(out[0].Bytes()) == 0 {
		t.Fatal("截止前未交付已获权号码")
	}
	// 等到实际截止后再提交，验证提交守卫而非一次性的查询条件。
	time.Sleep(time.Until(due))
	if tx.Commit() == nil || len(out[0].Bytes()) != 0 || tx.Rollback() != nil || f.repo.DB.HcmEvent.Query().ExistX(f.ctx) {
		t.Fatal("过期后仍可提交或留存查阅")
	}
}

// TestPER0019ExportOwner 原人、绑定、企业或租约不一致时，不得开始查询号码。
func TestPER0019ExportOwner(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	q := *f.batch
	f.batch = &q
	q.OwnerID++
	f.deny(t, f.ctx, tx)
	q.OwnerID--
	q.TenantID++
	f.deny(t, f.ctx, tx)
	q.TenantID--
	// 库内任务已失效，不能沿用调用方之前的状态。
	f.batch = tx.HcmPerBatch.UpdateOneID(q.ID).SetLeaseUntil(time.Now()).AddVersion(1).SaveX(f.ctx)
	f.deny(t, f.ctx, tx)
	f.batch = tx.HcmPerBatch.UpdateOneID(q.ID).SetLeaseUntil(time.Now().Add(time.Minute)).AddVersion(1).SaveX(f.ctx)
	tx.HcmPersonBinding.UpdateOneID(q.BindingID).SetEndedAt(time.Now()).ExecX(f.ctx)
	f.deny(t, f.ctx, tx)
	if f.checks != 0 || tx.HcmEvent.Query().ExistX(f.ctx) {
		t.Fatal("无效任务进入导出授权")
	}
}

// TestPER0019ExportTask 不能用同版同授权的其他命令或另一份受理摘要拼出本批。
func TestPER0019ExportTask(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	orig := f.batch
	q := *orig
	f.batch = &q
	q.CommandID++
	f.deny(t, f.ctx, tx)
	q.CommandID = orig.CommandID
	q.Digest = orig.ScopeDigest
	f.deny(t, f.ctx, tx)
	if f.checks != 0 || tx.HcmEvent.Query().ExistX(f.ctx) {
		t.Fatal("非原任务仍能查阅")
	}
}
