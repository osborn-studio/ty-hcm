// 管理端只按当前原单及修订核实实际报到，不因过期的任务池或他单报到改变进度。
package directory

import (
	"context"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0063DeskPoolState 已办任务不能靠相同代次和步骤显示批准动作。
func TestPER0063DeskPoolState(t *testing.T) {
	a, item := progress63()
	a.pool.task.State = "APPROVED"
	if _, ok := deskProgress(a, item); ok {
		t.Fatal("旧任务仍可操作")
	}
}

// TestPER0063Reported 先读另一版报到，再读同版。已报到不能退回未到或只改计划。
func TestPER0063Reported(t *testing.T) {
	a, item := progress63()
	a.attach63(t)
	a.Value.State, item.State = "APPROVED", "APPROVED"
	a.owners.docket.Stage = "ARRIVAL"
	a.pool = nil
	item.Actions = []string{"NO_SHOW", "CHANGE_PLAN", "ARRIVED"}
	// 不同修订的事实不能沿用。
	report63(a.Tx, 5).ExecX(a.ctx)
	p, err := a.storedProgress(item)
	if err != nil || !slices.Contains(p.Actions, "NO_SHOW") {
		t.Fatal("借另一版报到", err)
	}
	report63(a.Tx, 6).ExecX(a.ctx)
	p, err = a.storedProgress(item)
	if err != nil || p.Label != "待到岗，已报到" || !slices.Equal(p.Actions, []string{"ARRIVED"}) {
		t.Fatal("报到丢失", p, err)
	}
}

// attach63 两次读取共享同一张受理单和事务，回滚时核实清理结果。
func (a *approvalTicket) attach63(t *testing.T) {
	t.Helper()
	ctx, db := dirEntFixture(t)
	a.ctx = ctx
	// 保留事务到清理阶段，避免测试取消触发自动回滚。
	tx, err := db.Tx(context.WithoutCancel(ctx))
	if err != nil {
		t.Fatal(err)
	}
	a.Tx = tx
	t.Cleanup(func() {
		if err := tx.Rollback(); err != nil {
			t.Error(err)
		}
	})
}

// report63 每条只指向一个真实修订，两个版本不能共用办理凭据。
func report63(tx *ent.Tx, id int64) *ent.HcmPerArrivalCreate {
	return tx.HcmPerArrival.Create().SetTenantID(1).SetBookID(2).SetRevisionID(id).SetCaseID(5).
		SetMemberID(1).SetBindingID(1).SetActorKey("reporter").SetCommandID(id).
		SetKind("REPORT").SetEpisodeKey(orgDigest(id)).SetFactNo(1).SetActualDay(time.Now().UTC()).SetProofRef("reported").SetBasisDigest(orgDigest(id))
}
