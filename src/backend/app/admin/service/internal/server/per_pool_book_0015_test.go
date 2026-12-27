// 审批候选人的旧签署不能跨账套消费新登记的任务。
package server_test

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015BookChange 原账令牌失效，异账不能读取，原任务只供返回原账的合格人重新决定。
func TestPER0015BookChange(t *testing.T) {
	a := termsSetup(t)
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.switchPoolBook(t, out)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if task.State != "OPEN" || db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("跨账签署改变了任务或创建了执行")
	}
	// 切回后从待办取得当前签署。
	q := poolPending0015(t, a.checker, out)
	if a.checker.call(t, approvalPath+"change", q, 200)["state"] != "APPROVED" {
		t.Fatal("返回原账重新签署未获批准")
	}
}

// switchPoolBook 用审批人的当前成员获批开立另一本账，保留切换前的真实令牌和签署。
func (a *termEnv) switchPoolBook(t *testing.T, out object) {
	t.Helper()
	pair, login := *a.approvalEnv, *a.matchEnv
	login.reader, pair.matchEnv = a.checker, &login
	other := rosterBook(t, &pair)
	f := a.checker
	q := poolPending0015(t, f, out)
	old := *f
	f.token = f.call(t, "books/select", object{"bookId": other}, 200)["access_token"].(string)
	old.call(t, approvalPath+"change", q, 401)
	f.call(t, approvalPath+"change", q, 404)
	f.token = f.call(t, "books/select", object{"bookId": fmt.Sprint(a.book.ID)}, 200)["access_token"].(string)
}
