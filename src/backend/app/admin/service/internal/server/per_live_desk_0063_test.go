// P49、P73 用同一份在办登记读取真实进度，核对送审原键重试和审批前后操作。
package server_test

import (
	"slices"
	"testing"

	"github.com/go-kratos/kratos/v2/transport"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// preparedDesk63 先有真实登记，缺原件不能送审，归单后按同一原单读取。
func preparedDesk63(t *testing.T) (*originals21, object) {
	t.Helper()
	o := realOriginals21(t)
	installSeat0032(t, o.fixture)
	onboardFixture(t, o.approvalEnv)
	draft := o.completeEntry(t, false)
	o.call(t, approvalPath+"publish", approvalRule(t, o.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	o.prepare0037(t)
	o.d = o.db.Client.HcmPerDocket.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	// 禁止从已登记状态直接推定原件合格。
	if slices.Contains(liveProgress63(t, o.reader, o.d.CaseID).Actions, "SUBMIT") {
		t.Fatal("缺件仍有送审操作")
	}
	o.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	o.photo(t)
	return o, draft
}

// liveProgress63 与办理使用同一账号、选账及单号，动作不得从调用方传给查询。
func liveProgress63(t *testing.T, f *fixture, id int64) per.DeskProgress {
	t.Helper()
	ctx := transport.NewServerContext(viewer.NewSystemViewerContext(t.Context()), bearer21{token: f.token})
	p, err := f.platform.PersonnelDeskProgress(ctx, id)
	ensure(t, err)
	return p
}

// repeatedSubmit63 第二击和断网重发都用首次令牌，不得出现第二代审批或第二条任务。
func repeatedSubmit63(t *testing.T, a *approvalEnv, draft object) object {
	t.Helper()
	q := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	out := a.reader.call(t, approvalPath+"change", q, 200)
	for range 2 {
		next := a.reader.call(t, approvalPath+"change", q, 200)
		if next["caseId"] != draft["caseId"] || next["version"] != out["version"] || next["generation"] != out["generation"] {
			t.Fatal("重试发生另一次送审")
		}
	}
	// 同时检查业务落库，避免只重放成功的外观。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmTask.Query().CountX(ctx) != 1 || db.HcmPerNumberHold.Query().CountX(ctx) != 1 {
		t.Fatal("同一原单重复待办或留号")
	}
	return out
}

// TestPER0063LiveDesk 经办送审、独立审批和待到岗三个阶段均由原单的当前修订计算。
func TestPER0063LiveDesk(t *testing.T) {
	o, draft := preparedDesk63(t)
	a, id := o.approvalEnv, o.d.CaseID
	if before := liveProgress63(t, a.reader, id); before.Tab != "等 HR 核验" || before.Waiting != "经办 HR" || !slices.Contains(before.Actions, "SUBMIT") || slices.Contains(before.Actions, "ARRIVED") {
		t.Fatal("核验前越步", before)
	}
	sent := repeatedSubmit63(t, a, draft)
	p := liveProgress63(t, a.checker, id)
	if p.Tab != "审批中" || p.Waiting != "审批人" || !slices.Equal(p.Actions, []string{"APPROVE", "RETURN"}) {
		t.Fatal("非本次审批任务", p)
	}
	// 经办不享有自审或提前到岗权。
	mine := liveProgress63(t, a.reader, id)
	if mine.Tab != "审批中" || !slices.Equal(mine.Actions, []string{"WITHDRAW"}) {
		t.Fatal("经办在途动作不符", mine)
	}
	o.view(t, a.checker, sent)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	next := liveProgress63(t, a.reader, id)
	if next.Tab != "待到岗" || next.Waiting != "到岗确认人" || slices.Contains(next.Actions, "WITHDRAW") {
		t.Fatal("已批未转到岗", next)
	}
}

// TestPER0063NoApprover 撤去唯一审批资格后，原有经办会话不得显示送审或凭旧预览送出新单。
func TestPER0063NoApprover(t *testing.T) {
	o, draft := preparedDesk63(t)
	a := o.approvalEnv
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.HcmPerDocket.Query().OnlyX(ctx).CaseID
	request := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.revokeApproval(t)
	p := liveProgress63(t, a.reader, id)
	if slices.Contains(p.Actions, "SUBMIT") {
		t.Fatal("缺审批人仍允许送审")
	}
	// 原预览失效，重新准备仍无候选，业务库不得新增待办、预留或人员。
	a.reader.call(t, approvalPath+"change", request, 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if db.HcmTask.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerPerson.Query().ExistX(ctx) {
		t.Fatal("缺审批人仍落库")
	}
}
