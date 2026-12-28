// P70 跨账套冲突只提示当前用户有权查阅的原件。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// otherEntry70 在独立门店受理同人的重新入职，原单号和日期取自另一账套工作台。
func (x *exitPair70) otherEntry70(t *testing.T, b *crossBook60, day string) string {
	t.Helper()
	cloneCatalog60(t, b.x, b.book)
	cloneGrant60(t, b.x, b.book, b.grantIn(t, x.book.ID, x.maker.User.UserID, "entry"))
	db, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { _ = db.Rollback() }()
	// 用同一人员号在另一账套登记入职，保留该门店的单据归属。
	r := x.otherRevision70(t, b, db, day)
	f := issueInput(t, x.approvalEnv, r)
	f.subject = db.HcmPerPerson.GetX(x.ctx, x.job.PersonID).PersonKey
	q := f.record14(x.ctx, db)
	q.Store = 4002
	_, err = q.Open(x.ctx, db)
	require.NoError(t, err)
	require.NoError(t, db.Commit())
	// 从另一账套的工作台回读原单，核实冲突提示所用日期。
	id := fmt.Sprint(r.CaseID)
	require.Equal(t, day, e2eDesk(t, loginSelect60(t, x.reader, b.book), "mine", id)["effectiveOn"])
	return id
}

// otherRevision70 单据、当前修订和登记共用一个事务。
func (x *exitPair70) otherRevision70(t *testing.T, b *crossBook60, db *ent.Tx, day string) *ent.HcmRevision {
	t.Helper()
	g := b.grantIn(t, b.book, x.maker.User.UserID, "entry")
	c := db.HcmCase.Create().SetTenantID(1).SetBookID(b.book).SetCompanyKey("co1").SetBusinessCode("PER").SetObjectKey(rand.Text()).SaveX(x.ctx)
	raw, _ := digestSpec(t, object{"Store": "4002", "Object": "a", "Owner": "m1", "Segment": "other", "Key": "other", "Version": "1",
		"Data": object{"arrival_date": day, "employer_key": "co1"}})
	return db.HcmRevision.Create().SetTenantID(1).SetCaseID(c.ID).SetBookID(b.book).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(g.MembershipID).SetOwnerBindingID(g.BindingID).SetFormKey("entry").SetFormVersion("1").
		SetSubjectKey("4002").SetPayload(raw).SetApprovalState("DRAFT").SaveX(x.ctx)
}

// TestPER0071CrossBookConflict 同一笔冲突在撤销另一账套权利后不能再透露单号或日期。
func TestPER0071CrossBookConflict(t *testing.T) {
	x := pairExit70(t)
	merge := x.request70(t, "MERGE")
	requests := map[string]object{
		pairPath29 + "open":      merge,
		approvalPath + "preview": x.correction70(),
		approvalPath + "change":  pendingAction(t, x.reader, x.correction70()),
	}
	b := &crossBook60{x: x.formal0037, book: createBook60(t, x.formal0037)}
	day := x.last.AddDate(0, 0, 1).Format(time.DateOnly)
	id := x.otherEntry70(t, b, day)
	want := fmt.Sprintf("与单据 %s（%s）冲突，请先核对原单后再办理。", id, day)
	x.tryConflict70(t, b, requests, want)
}

// tryConflict70 相同请求前后各试一次，只改变对冲突单的查阅权。
func (x *exitPair70) tryConflict70(t *testing.T, b *crossBook60, requests map[string]object, want string) {
	t.Helper()
	for _, visible := range []bool{true, false} {
		// 仅收回原单所在账套的权利，主账办理范围不变。
		if !visible {
			b.revokeIn(t, b.book, x.maker.User.UserID, "entry")
		}
		for path, req := range requests {
			t.Run(fmt.Sprintf("%s/visible=%t", path, visible), func(t *testing.T) {
				checkHint70(t, x.refused70(t, path, req), visible, want)
			})
		}
	}
}

// checkHint70 错误体也不能通过附加字段泄露原单。
func checkHint70(t *testing.T, reply object, visible bool, want string) {
	t.Helper()
	if !visible {
		want = "请联系有权限的 HR 办理"
	}
	require.Equal(t, want, reply["message"])
	require.Len(t, reply, 4)
	meta, _ := reply["metadata"].(object)
	require.Len(t, meta, 1)
	require.NotEmpty(t, meta["traceId"])
}
