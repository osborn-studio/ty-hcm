// 同名三人使用独立证件，正式送审前逐位核看，不能按姓名自动归并。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071TwoNames 核对两位候选时漏一拒绝，逐位核清后再由独立审批人批准。
func TestPER0071TwoNames(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	app := formalApplicant0037{Name: "合成同名员工"}
	first := x.employ0037(t, app)
	employNamedApplicant28(t, x, app)
	x.prepareApplicant0037(t, app)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	v.verifyAllEntries37(t)
	rows := activeNameRows28(t, x, d.RevisionID)
	require.Len(t, rows, 2)
	require.NotEqual(t, *rows[0].CandidateID, *rows[1].CandidateID)
	// 两张原件任务来自同一修订，先核其中一人。
	decideName28(t, x.checker, nameTask28(t, x.checker, rows[0].ID))
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Nil(t, x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).PersonID)
	decideName28(t, x.checker, nameTask28(t, x.checker, rows[1].ID))
	x.completeNames71(t, v, first.PersonID)
}

// completeNames71 送审、批准、亲验、确认及重放，检查只多一名新员工。
func (x *formal0037) completeNames71(t *testing.T, v *intake0035, first int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	before := db.HcmPerPerson.Query().CountX(ctx)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	final := x.arrive0037(t, v, ap)
	require.NotEqual(t, first, final.PersonID)
	require.Equal(t, before+1, db.HcmPerPerson.Query().CountX(ctx))
}
