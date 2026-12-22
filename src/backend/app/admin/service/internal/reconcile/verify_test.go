// 回退演练逐阶段读取数据库和真实的身份及受理结果。
package reconcile

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// verify 重建服务与账号会话，原请求只能取得受理时的回执。
func (f *fixture) verify(t *testing.T, b archive) {
	t.Helper()
	actor := f.login(t)
	if actor != f.actor {
		t.Fatal("管理身份或配置版本变化")
	}
	got, err := roles.New(f.db.Client).Change(f.ctx, actor, f.accepted)
	check(t, err)
	if got != f.response {
		t.Fatal("首份角色受理回执发生变化")
	}
	f.unchanged(t)
	// 管理员重登和受理查询也不能产生增量。
	diff := Compare(b.before, f.capture(t))
	if !diff.CanRestore() || diff.CanSwitch() || len(diff.Pending) != 2 {
		t.Fatal("不得切换或重发未决指令", diff)
	}
	t.Logf("管理覆盖及原回执有效，%d 行无差异，待核 %v，切换已阻断", len(b.before.rows), diff.Pending)
}

// unchanged 分别核实有效身份、历史绑定、预约、审计和原指令的执行次数。
func (f *fixture) unchanged(t *testing.T) {
	db := f.db.Client
	if db.HcmPersonBinding.Query().CountX(f.ctx) != 2 || db.HcmAssignment.Query().CountX(f.ctx) != 2 {
		t.Fatal("身份历史或分配丢失")
	}
	row := db.HcmMemberScope.GetX(f.ctx, f.future)
	if row.RevokedAt == nil || !row.RevokedAt.Equal(f.at.Add(32*hour)) || !row.ValidFrom.Equal(f.at.Add(24*hour)) {
		t.Fatal("预约期限变化")
	}
	// 核对唯一在途指令并按原回执查找对应命令和事件。
	execution := db.HcmExecution.Query().OnlyX(f.ctx)
	if execution.State != "CHECKING" || execution.AttemptNo != 1 {
		t.Fatal("未知指令未保全或重复执行")
	}
	cmd := db.HcmCommand.Query().Where(hcmcommand.ResultRef(execution.InstructionKey)).OnlyX(f.ctx)
	event := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(f.ctx)
	if cmd.Outcome != "ACCEPTED" || event.TraceID != cmd.TraceID {
		t.Fatal("原始受理与审计失联")
	}
}
