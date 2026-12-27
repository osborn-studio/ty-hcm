// 真实旧号不再消耗公司号额，未到决定只审本单是否需要发新号。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0043RetainedNumber 只有本公司已核实的本人主号可以在号尽时免领新号。
func TestPER0043RetainedNumber(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	a.exhausted43(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := person0034(t, a.approvalEnv, a.docket.SubjectKey)
	db.HcmPerDocket.UpdateOneID(a.docket.ID).SetPersonID(p.ID).ExecX(ctx)
	a.companyNumber43(t, p.ID, "co2", "COMPANY")
	a.companyNumber43(t, p.ID, "co1", "ALIAS")
	a.officer.call(t, approvalPath+"preview", q, 409)
	// 未离开公司范围的旧主号可复用。取消不改号、不领号。
	a.companyNumber43(t, p.ID, "co1", "COMPANY")
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.officer, q)["execution"])
	a.officer.call(t, approvalPath+"change", q, 200)
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, a.docket.ID).Stage)
	require.Equal(t, 3, db.HcmPerStaffOwner.Query().CountX(ctx))
	require.Zero(t, db.HcmPerNumberHold.Query().CountX(ctx))
	require.Nil(t, db.HcmPerDecision.Query().OnlyX(ctx).CheckMemberID)
}

// companyNumber43 永久号主及其用途分别登记，保留跨公司和别号干扰项。
func (a *registeredExecution) companyNumber43(t *testing.T, person int64, company, role string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	day := a.before.BusinessDate.AddDate(-1, 0, 0)
	num := map[string]string{"COMPANY": "Y00001", "ALIAS": "Y00002"}[role]
	o := db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey(company).SetStaffNo(num).SetSubjectKey(a.docket.SubjectKey).
		SetProofKey(company + role).SetRevisionID(a.before.ID).SaveX(ctx)
	db.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(a.before.BookID).SetCompanyKey(company).SetPersonID(person).
		SetOwnerID(o.ID).SetRole(role).SetRevisionID(a.before.ID).SetValidFrom(day).ExecX(ctx)
}
