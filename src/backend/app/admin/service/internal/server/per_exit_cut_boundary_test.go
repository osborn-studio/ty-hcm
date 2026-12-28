// 未知来源和跨账套清退必须单独核对本人及真实工作，不能跳过截止或代另一账套操作。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	as "go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPERExitCutInventoryMissing 无工作链接的存量直授，清点前仅在本人没有过期离职时可照旧使用。
func TestPERExitCutInventoryMissing(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	id, login := a.newExitReader(t)
	a.issue52(t)
	a.unverifyExitInventory(t)
	a.pendingReaderGrant(t, id)
	// 两次请求使用完全相同的凭据，只有工作截止发生变化。
	user, _ := a.loginHTTP(t, login)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	user.call(t, perCapabilitiesPath, nil, 403)
}

// TestPERExitCutOtherBook 另一账套的旧关联必须转人工，不能由当前账套直接收走或写成功回执。
func TestPERExitCutOtherBook(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	link := a.foreignCutLink(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.ErrorContains(t, err, "人工核实")
	require.Zero(t, n)
	db := a.db.Client
	require.Nil(t, db.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	require.Equal(t, "MANUAL", db.HcmPerDelivery.GetX(a.ctx, task.ID).State)
	require.Nil(t, db.HcmPerAccessLink.GetX(a.ctx, link.ID).EndedAt)
	require.Nil(t, db.HcmAssignment.GetX(a.ctx, link.GrantRowID).RevokedAt)
	a.notRevoked(t)
}

// foreignCutLink 通过正式开账建立第二本账，模拟遗留的跨账关联待两方核实。
func (a *exitCut52) foreignCutLink(t *testing.T) *ent.HcmPerAccessLink {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	book := rosterBook(t, a.approvalEnv)
	row := db.HcmAssignment.Query().Where(as.BookIDNEQ(a.book.ID)).OnlyX(ctx)
	require.Equal(t, fmt.Sprint(book), fmt.Sprint(row.BookID))
	cmd := db.HcmCommand.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetActorKey("operator:1").
		SetActionCode("PER_GRANT").SetObjectKey("assignment").SetRequestKey("foreign-cut").SetTraceID("foreign-cut").
		SetRequestDigest(strings.Repeat("d", 64)).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(row.ID)).SaveX(ctx)
	return db.HcmPerAccessLink.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetEmploymentID(a.job.ID).
		SetKind("ASSIGNMENT").SetGrantRowID(row.ID).SetCommandID(cmd.ID).SetProofRef("foreign-cut").SaveX(ctx)
}

// pendingReaderGrant 从平台直授入口生成一项未清点的存量来源。
func (a *formalExit52) pendingReaderGrant(t *testing.T, id int64) {
	t.Helper()
	q := directRequest(t, a.fixture, id, "GRANT")
	q["itemId"], q["until"] = "per.roster", time.Now().UTC().AddDate(0, 0, 10).Format(time.RFC3339)
	q["dateTo"] = time.Now().UTC().AddDate(0, 0, 8).Format(time.DateOnly)
	directCommit(t, a.fixture, q)
	row := a.db.Client.HcmDirectGrant.Query().Where(g.UserID(id)).OnlyX(a.ctx)
	pendingSource(t, a.fixture, "DIRECT_GRANT", row.ID)
}
