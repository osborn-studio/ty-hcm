// 同一雇佣的正式异动和离职在送审时只能留一份在办。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"testing"
	"time"
)

// TestPER0069Move 两张独立原单从同一工作版本送审，按企业锁顺序确定胜者。
func TestPER0069Move(t *testing.T) {
	t.Run("MoveFirst", func(t *testing.T) { move69(t, false) })
	t.Run("ExitFirst", func(t *testing.T) { move69(t, true) })
}

// drafts69 复用同版正式目录与当前工作，分别取得调薪和离职的有效预览。
func drafts69(t *testing.T, c *signedExit78) [2]object {
	m, e := c.m, c.e
	m.advance7(t, 1)
	pay := m.action7(1)
	pay["kind"], pay["amount"] = "PAY", "12947.58"
	exit := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": e.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(e.job.Version), "lastDay": e.last.Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成到期说明"}
	a := m.reader.call(t, movePath44, pay, 200)
	b := e.reader.call(t, issuePath50, exit, 200)
	return [2]object{approvalAction(a, "SUBMIT"), approvalAction(b, "SUBMIT")}
}

// move69 后到者须保留原草稿，不能提前生成停权、交接或工资变更。
func move69(t *testing.T, reverse bool) {
	c := signedExitSetup78(t)
	q := drafts69(t, c)
	f := c.x.reader
	before := jobState78(t, c.x.db.Client, c.x.ctx, c.m.job.ID)
	got := ordered69(t, f, reverse, [2]act69{change69(t, f, q[0]), change69(t, f, q[1])})
	order := order69{reverse: reverse}.indices()
	require.Equal(t, 200, got[order[0]])
	require.Equal(t, 409, got[order[1]])
	// 同键重放不能再次受理，后到者也不能利用重试抢在办。
	f.call(t, approvalPath+"change", q[order[0]], 200)
	f.call(t, approvalPath+"change", q[order[1]], 409)
	checkMove69(t, c, q[order[0]], q[order[1]])
	before.same(t, jobState78(t, c.x.db.Client, c.x.ctx, c.m.job.ID))
}

// checkMove69 从两张修订及未关闭的互斥行核对胜者。
func checkMove69(t *testing.T, c *signedExit78, won, lost object) {
	db, ctx := c.x.db.Client, c.x.ctx
	a, b := perContentionCaseID(t, won), perContentionCaseID(t, lost)
	r := db.HcmRevision.Query().Where(hcmrevision.CaseID(a)).OnlyX(ctx)
	require.Equal(t, "PENDING", r.ApprovalState)
	require.NotNil(t, r.AcceptNo)
	left := db.HcmRevision.Query().Where(hcmrevision.CaseID(b)).OnlyX(ctx)
	require.Equal(t, "DRAFT", left.ApprovalState)
	require.Nil(t, left.AcceptNo)
	held := db.HcmPerExclusion.Query().Where(hcmperexclusion.CaseIDIn(a, b), hcmperexclusion.ClosedAtIsNil()).OnlyX(ctx)
	require.Equal(t, a, held.CaseID)
	require.False(t, db.HcmPerExitCurrent.Query().ExistX(ctx))
}
