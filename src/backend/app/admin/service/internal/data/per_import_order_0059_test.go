// 锁定同一上传、开户计划和企业后，受理与归单只使用一个事务。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// chosen59 固定测试时已选的账套。
type chosen59 int64

// Current 约束当前经办账套。
func (b chosen59) Current(id int64) bool { return int64(b) == id }

// Revision 选账未变化。
func (b chosen59) Revision() uint64 { return 1 }

// order59 建立合成本人登记原件，上传绑定与实际经办绑定一致。
func order59(t *testing.T, ctx context.Context, r UploadRepo) UploadPlan {
	t.Helper()
	raw, err := perfile.HireLayout.Template([]string{"0001"})
	if err != nil {
		t.Fatal(err)
	}
	p := plan20(raw)
	p.Category, p.Extension, p.Binding = "IMPORT", "xlsx", 9
	begin20(t, ctx, r, p)
	if _, err = r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPER0059ImportOrder 先核锁和原件，再验证提交恰好跨截止点时全组回滚。
func TestPER0059ImportOrder(t *testing.T) {
	r, ctx, now := fixture20(t)
	r.Store.Session.SelectionEnabled, r.Store.Session.Choice = true, chosen59(2)
	p := order59(t, ctx, r)
	calls := 0
	op := importOrder59(t, p, &calls)
	if out := r.TryImport(ctx, p, op); out.Err != nil || calls < 2 {
		t.Fatal("锁前后未核实", calls, out.Err)
	}
	// 再次解开相同原件，模拟处理完成瞬间抵达首传截止。
	op.Run = expireOrder59(p, now)
	out := r.TryImport(ctx, p, op)
	if out.Err == nil || !out.CommitUnknown || r.Store.DB.HcmPerSecret.Query().ExistX(ctx) {
		t.Fatal("超期仍提交或误作可重试", out)
	}
}

// importOrder59 获取实际原件的同时确认同一事务已包含开户计划依赖。
func importOrder59(t *testing.T, p UploadPlan, calls *int) ImportOperation {
	t.Helper()
	op := roles.AccountOperation{Write: true, Username: "new-hire", Related: func(context.Context, *ent.Tx) ([]uint32, error) { *calls++; return []uint32{7}, nil }}
	return ImportOperation{Accounts: op, Run: func(_ context.Context, tx *ent.Tx, s roles.AccountSnapshot, b *ImportSource) error {
		rows, err := b.OriginalRows(tx, p, perfile.HireLayout)
		if err != nil || s.Now.IsZero() || len(rows) != 1 || rows[0].Values["入职登记号"] != "0001" {
			t.Fatal("原件不符", err)
		}
		return nil
	}}
}

// expireOrder59 先写入受控报告，再使原件到期，保证校验位于提交前。
func expireOrder59(p UploadPlan, now *time.Time) func(context.Context, *ent.Tx, roles.AccountSnapshot, *ImportSource) error {
	return func(c context.Context, tx *ent.Tx, _ roles.AccountSnapshot, b *ImportSource) error {
		rows, err := b.OriginalRows(tx, p, perfile.HireLayout)
		if err != nil {
			return err
		}
		_, err = b.SaveIssues(c, "company", rows)
		*now = now.Add(24 * time.Hour)
		return err
	}
}
