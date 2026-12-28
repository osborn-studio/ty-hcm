// 新人导入须能凭原登记完成本人填写、送审和到岗。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
)

// TestPER0059FormalOnboard 两行独立回执均要用导入原单办结，不能另发手工单。
func TestPER0059FormalOnboard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	importPost59(t, x)
	sheet := hireFile57(t, x)
	sheet[0].Rows[1][5], sheet[0].Rows[2][5] = "post2", "post2"
	q := uploadIntake57(t, x, sheet)
	q["snapshot"] = x.reader.call(t, intakePath57+"preview", q, 200)["snapshot"]
	before := x.db.Client.User.Query().CountX(x.ctx)
	got := x.reader.call(t, intakePath57+"confirm", q, 200)
	require.Len(t, intakeCases58(t, got), 2)
	checkHireReceipt59(t, x, x.reader.call(t, intakePath57+"confirm", q, 200), before)
	// 只按模板登记号定位本人，回执顺序不能决定归属。
	arriveImport59(t, x, sheet[0].Rows[1], 1)
	arriveImport59(t, x, sheet[0].Rows[2], 2)
	require.Equal(t, 3, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}

// importPost59 独立核准有唯一上级岗位的录用岗。
func importPost59(t *testing.T, x *formal0037) {
	x.manager0037(t)
	db := x.db.Client
	pos := db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post2").SetName("新聘岗位").SetStatus("ON").SaveX(x.ctx)
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(x.ctx)
	m := &formalMove7{formal0037: x}
	m.publish7(t, 4001, "POST", object{"orgVersionId": org, "positionKey": "post2", "employerKey": "co1", "departmentId": 4001, "quotaKey": "quota2", "positionId": pos.ID, "locationKey": "S1", "rosterRevision": 1, "reportsTo": "post1"})
	m.capacity7(t, 4001, 2)
}

// arriveImport59 核实登记号已绑定独立主体和原单，再以本人身份填报。
func arriveImport59(t *testing.T, x *formal0037, row []string, n int) {
	t.Helper()
	x.person = formalApplicant0037{Name: row[1]}.applicant0037(n)
	reg := x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(row[0])).OnlyX(x.ctx)
	require.NotNil(t, reg.CaseID)
	require.NotEqual(t, reg.RegKey, reg.SubjectKey)
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(*reg.CaseID)).OnlyX(x.ctx)
	require.Equal(t, reg.SubjectKey, d.SubjectKey)
	require.Equal(t, "FILL", d.Stage)
	// 复用正式手工入职的十项核验、审批和实际雇佣回读。
	v, ap := x.approve0037(t, d)
	x.arrive0037(t, v, ap)
}
