// 混件只在受控后台生成接办和提醒投递，不自动发送明文。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// mixed56 归属、原批及经办部门均使用隔离库中的合成来源。
func mixed56(t *testing.T) *trial56 {
	f := overdue55(t)
	db, ctx := f.repo.Store.DB, f.ctx
	db.Membership.UpdateOneID(3).SetOrgUnitID(1).ExecX(ctx)
	db.OrgUnit.UpdateOneID(1).SetLeaderID(7).ExecX(ctx)
	f.scope.Mixed = true
	// 首次未拆清，整体关闭后无任何正常查阅入口。
	if k, err := f.repo.Seal(ctx, f.q.Ref); err != nil || k.Epoch != 0 {
		t.Fatal("误删混件", err)
	}
	return f
}

// leader56 仅合成场景的原经办部门及负责人有接办资格。
func leader56(_ context.Context, _ *ent.Tx, source MixedSource) (uint32, error) {
	if source.Tenant != 1 || source.Book != 2 || source.Case != 4 || source.Command != 3 {
		return 0, errSecret
	}
	return 1, nil
}

// TestPER0056Dispatch 当日只接一次，次日开始每天提醒，失权、人员请求和办结后不再发。
func TestPER0056Dispatch(t *testing.T) {
	f := mixed56(t)
	ctx, db := f.ctx, f.repo.Store.DB
	now := time.Date(2026, 12, 27, 15, 59, 0, 0, time.UTC)
	job := MixedJob{Repo: f.repo, Department: leader56, now: func() time.Time { return now }}
	if job.Run(viewer.WithMember(ctx, 7, 1), f.q.Ref) == nil {
		t.Fatal("请求冒充后台任务")
	}
	f.runMixed56(t, job, 1)
	first := db.HcmPerDelivery.Query().OnlyX(ctx)
	if first.TargetRef != "HR/1/7" || first.Kind != "MIXED_ASSIGN" || first.State != "PENDING" {
		t.Fatal("接办目标错误")
	}
	// 上海跨日，UTC 仍是同一日。
	now = now.Add(time.Minute)
	f.runMixed56(t, job, 2)
	now = now.AddDate(0, 0, 1)
	f.runMixed56(t, job, 3)
	f.scope.Preserved = true
	now = now.AddDate(0, 0, 1)
	f.runMixed56(t, job, 3)
}

// runMixed56 重入不重复创建当日的投递意图。
func (f *trial56) runMixed56(t *testing.T, job MixedJob, want int) {
	t.Helper()
	first := job.Run(f.ctx, f.q.Ref)
	again := job.Run(f.ctx, f.q.Ref)
	if first != nil || again != nil || f.repo.Store.DB.HcmPerDelivery.Query().CountX(f.ctx) != want {
		t.Fatal("接办或提醒不符", first, again)
	}
}

// TestPER0056MissingOwner 无真实部门负责人时保持封闭，不允许猜接办人。
func TestPER0056MissingOwner(t *testing.T) {
	f := mixed56(t)
	f.repo.Store.DB.OrgUnit.UpdateOneID(1).ClearLeaderID().ExecX(f.ctx)
	job := MixedJob{Repo: f.repo, Department: leader56}
	if job.Run(f.ctx, f.q.Ref) == nil || f.repo.Store.DB.HcmPerDelivery.Query().ExistX(f.ctx) {
		t.Fatal("无负责人仍已投递")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
}
