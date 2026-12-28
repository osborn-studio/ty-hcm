// 两个独立登录并发竞争同一张开放式待办。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// role0015 为两名有审批权的成员指派同一个规则角色。
func role0015(t *testing.T, a *approvalEnv) uint32 {
	t.Helper()
	f := a.fixture
	role := bookRoleAction(t, f, object{"action": "CREATE", "name": "合成受理", "code": "pool-test", "description": "合成成员组"})
	id, store, source := c39ApproveRole(t, f, role, "per.entry")
	bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	uid := f.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	// 真实成员各自通过目录获权。角色本身不附赠任何审批授权。
	for _, account := range []any{a.account, float64(uid)} {
		in := editExisting(t, f, account)
		allocation := editorAllocation(id, store)
		allocation["sourceVersion"], allocation["choices"] = source, []object{choice("per.entry", store)}
		in["allocations"] = []object{allocation}
		f.call(t, editorPath+"/preview", in, 200)
		f.call(t, editorPath+"/apply", in, 200)
	}
	return id
}

// poolPending0015 组池后分别查真实待办、生成本人凭据。
func poolPending0015(t *testing.T, f *fixture, out object) object {
	t.Helper()
	desk := f.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	if desk["pending"] != "1" || sizeOf(desk["items"]) != 1 {
		t.Fatal("合格成员未看到唯一待办")
	}
	return pendingAction(t, f, approvalAction(out, "APPROVE"))
}

// TestPER0015PoolRace 同时抢办，只有一人可写入审批、执行和已办记录。
func TestPER0015PoolRace(t *testing.T) {
	pair, d, requests := poolRaceSetup0015(t)
	pair.compete(t, requests[0], requests[1])
	checkWinner0015(t, pair.db.Client, d)
}

// poolRaceSetup0015 随机竞争和指定顺序共用同一企业目录、候选人和已预览请求。
func poolRaceSetup0015(t *testing.T) (*approvalEnv, *ent.HcmPerDocket, [2]object) {
	t.Helper()
	a := termsSetup(t)
	agent := a.approvalAgent(t, "term_approve")
	role := role0015(t, a.approvalEnv)
	a.call(t, termPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "ROLE", "roleId": role}), 200)
	draft, d := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	first := poolPending0015(t, agent, out)
	second := poolPending0015(t, a.checker, out)
	// 只有本次竞争的两个请求使用候选身份。
	pair := *a.approvalEnv
	pair.reader = agent
	return &pair, d, [2]object{first, second}
}

// checkWinner0015 不依赖具体哪位先到，核对留存的办理人、证据和所有来源。
func checkWinner0015(t *testing.T, db *ent.Client, d *ent.HcmPerDocket) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if task.State != "APPROVED" || task.HandledBy == nil || task.AssigneeBindingID == nil || task.Version != 2 {
		t.Fatal("未原子记录先处理者")
	}
	rows := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.TaskID(task.ID), hcmpertaskpool.ClosedAtNotNil()).AllX(ctx)
	// 两名竞争者的来源都应关闭，不能因另一人落败而丢失参与记录。
	if len(rows) != 2 || rows[0].ActorKey == rows[1].ActorKey {
		t.Fatal("竞争来源未全部关闭")
	}
	proof := db.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(d.RevisionID), hcmperevidence.EventKey("APPROVE")).OnlyX(ctx)
	who := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RevisionID(d.RevisionID), hcmperinvolvement.RoleCode("APPROVER")).OnlyX(ctx)
	if who.BindingID != *task.AssigneeBindingID || who.BindingID != proof.BindingID || proof.CommandID != who.CommandID {
		t.Fatal("竞争者身份与已办记录不一致")
	}
	if db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx) != 1 {
		t.Fatal("终审执行未唯一落地")
	}
}
