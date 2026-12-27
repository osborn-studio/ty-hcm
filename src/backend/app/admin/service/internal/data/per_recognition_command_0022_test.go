// 核验命令在当前授权下按原请求回读，不能借另一代或另一请求重做。
package data

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022Request 必须由请求带来有效标识，拒绝时不留受理或核验。
func TestPER0022Request(t *testing.T) {
	f := setup22(t)
	db := f.repo.Store.DB
	before := db.HcmCommand.Query().CountX(f.ctx)
	for _, key := range []string{"", "bad key", strings.Repeat("a", 129), "无效"} {
		d := per.PhotoReview{RequestKey: key, Choice: "PASS", Checked: true}
		if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
			t.Fatal("未拒绝无效请求号")
		}
	}
	if db.HcmCommand.Query().CountX(f.ctx) != before || db.HcmPerReview.Query().ExistX(f.ctx) {
		t.Fatal("无效请求仍受理")
	}
}

// TestPER0022Conflict 同号换结论、说明、人工发现或代次均不允许，失权不能回读。
func TestPER0022Conflict(t *testing.T) {
	f := setup22(t)
	d := per.PhotoReview{RequestKey: "hr-1", Checked: true, Choice: "PASS", Reason: "合成说明"}
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err != nil {
		t.Fatal(err)
	}
	other := d
	other.Reason += "改"
	f.conflict(t, other)
	other = per.PhotoReview{RequestKey: d.RequestKey, Checked: true, Choice: "RETURN", Reason: d.Reason}
	f.conflict(t, other)
	// 回执仍依赖当前核验资格。
	other.Choice, other.Finding = "PASS", per.Different
	f.conflict(t, other)
	f.denied = true
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
		t.Fatal("失权仍可重放")
	}
	f.denied = false
	f.target.Job.Generation++
	f.conflict(t, d)
}

// conflict 原请求号异义必须命中受理冲突，不能只靠同代已办判断。
func (f *scene22) conflict(t *testing.T, d per.PhotoReview) {
	t.Helper()
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("同号异义未返回冲突", err)
	}
}

// TestPER0022ReviewRollback 变更记录失败时，核验、说明、事件和命令均不能残留。
func TestPER0022ReviewRollback(t *testing.T) {
	f := setup22(t)
	db, ctx := f.repo.Store.DB, f.ctx
	secrets := db.HcmPerSecret.Query().CountX(ctx)
	commands := db.HcmCommand.Query().CountX(ctx)
	db.HcmPerChange.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("合成失败")
		})
	})
	d := per.PhotoReview{RequestKey: "rollback", Checked: true, Choice: "RETURN", Reason: "合成说明"}
	if _, err := f.repo.Review(ctx, f.target.Job, d); err == nil {
		t.Fatal("变更失败仍回执")
	}
	// 重新从主库检查整笔事务。
	if db.HcmPerSecret.Query().CountX(ctx) != secrets || db.HcmCommand.Query().CountX(ctx) != commands ||
		db.HcmPerReview.Query().ExistX(ctx) || db.HcmEvent.Query().ExistX(ctx) {
		t.Fatal("失败事务残留办理数据")
	}
}
