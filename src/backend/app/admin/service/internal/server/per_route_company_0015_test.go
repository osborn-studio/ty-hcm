// 同店更换雇主不增加接收步骤，但门店、公司、资料版本及锁期分别核实。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// moveCompanies15 使用目录既有 COMPANY 叶子，保留原门店授权，不能拿工资组充当公司。
func moveCompanies15(rows []object) []object {
	for _, row := range rows {
		switch row["action"] {
		case "transfer", "transfer_approve", "transfer_execute", "transfer_takeover":
			stores := append([]object{}, row["objects"].([]object)...)
			for co, key := range map[string]string{"co1": "4051", "co2": "4052"} {
				stores = append(stores, object{"id": "org-" + co, "name": "公司" + co, "kind": "COMPANY", "key": key, "group": ""})
			}
			row["objects"] = stores
			// 处置与执行分别授权，范围沿用同一份组织目录。
			if row["action"] == "transfer_execute" {
				rows = append(rows, companyControls17(row)...)
			}
		}
	}
	return rows
}

// companyMove15 目标雇主另行批准工号和用工状态，登记两侧均为同一门店编号。
func (a *transferEnv) companyMove15(t *testing.T) (object, *ent.HcmPerDocket) {
	t.Helper()
	c := storeRoute15{"TRANSFER", true}
	target := c.target(t, a)
	for key, value := range a.destination("co2") {
		switch key {
		case "company", "legal", "payor", "staffNo", "status", "relation":
			target[key] = value
		}
	}
	draft := c.draftFor(t, a, target)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := docket0015(t, a.approvalEnv, "transfer", db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
	d = db.HcmPerDocket.UpdateOneID(d.ID).SetOtherOrgID(4001).AddVersion(1).SaveX(ctx)
	return draft, d
}

// companyRights15 同一门店仍须独立核对两家公司的经办和审批权。
func (a *transferEnv) companyRights15(t *testing.T, both bool) {
	t.Helper()
	a.companyUnit15(t, 4051, "co1")
	a.companyUnit15(t, 4052, "co2")
	a.transferGrant(t, a.userID, "transfer", "org-co1")
	a.transferGrant(t, a.userID, "transfer", "org-co2")
	a.transferGrant(t, a.account, "transfer_approve", "org-co1")
	if both {
		a.transferGrant(t, a.account, "transfer_approve", "org-co2")
	}
}

// companyUnit15 企业树按稳定组织号签发授权，实际审批比较的是已核准且可唯一还原的公司编码。
func (a *transferEnv) companyUnit15(t *testing.T, id uint32, code string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyX(ctx).ParentID
	db.OrgUnit.Create().SetID(id).SetTenantID(1).SetParentID(*root).SetCode(code).SetName(code).SetType("COMPANY").SetStatus("ON").ExecX(ctx)
	day, start := entryOriginDay(t, a.book.TimeZone)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(int64(id)).SetParentID(int64(*root)).SetKind("COMPANY").SetName(code).SetCode(code).SetStatus("ON").
		SetApprovalID("org-" + code).SetEvidence("公司核准").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start).ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(int64(id)).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
}

// TestPER0015CompanyChange 实际一步批准，目标公司的锁期仍应阻止执行。
func TestPER0015CompanyChange(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	a.transferGrant(t, a.account, "transfer_execute", "a")
	seedMatrix12(t, a.approvalEnv, "co2")
	(matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a.approvalEnv, "co2")
	draft, d := a.companyMove15(t)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	approved := approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	a.assertSteps15(t, d.RevisionID, []string{"approve"})
	// 目标侧单独配置锁定日期，原公司没有锁。
	a.checkOtherCompany15(t, d, approved)
}

// checkOtherCompany15 冻结两侧版本，独立登记目标公司阻碍，不建立新雇佣。
func (a *transferEnv) checkOtherCompany15(t *testing.T, d *ent.HcmPerDocket, approved object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, d.RevisionID)
	var snap struct {
		Docket struct {
			Company      int64 // 原公司版本。
			OtherCompany int64 // 目标公司版本。
			OtherStore   int64 // 目标公司的门店独立版。
		}
	}
	ensure(t, json.Unmarshal(row.Snapshot, &snap))
	if snap.Docket.Company == 0 || snap.Docket.OtherCompany == 0 || snap.Docket.OtherStore == 0 {
		t.Fatal("同店跨公司遗漏资料版本")
	}
	a.moveLock15(t, row, "co2")
	a.transferGrant(t, a.account, "transfer_execute", "org-co1")
	a.transferGrant(t, a.account, "transfer_execute", "org-co2")
	b := approvalConfirm(t, a.checker, entryAction(approved, "BLOCK"))
	(&closing0017{termEnv: a.termEnv, row: row}).blocked(t, b)
}

// TestPER0015OneCompany 只有原公司审批授权时，不能用相同店号代替目标公司资格。
func TestPER0015OneCompany(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, false)
	seedMatrix12(t, a.approvalEnv, "co2")
	draft, d := a.companyMove15(t)
	out := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if out["reason"] != "PER_CONFLICT" || db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("只持一侧公司审批权仍然送审")
	}
	// 补齐另一侧后才能送审，撤销后不能继续使用旧待办。
	grant := a.transferGrant(t, a.account, "transfer_approve", "org-co2")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	revokePolicy11(t, a.approvalEnv, grant)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
}

// TestPER0015CompanyLimits 双侧资料版和经办权缺一不可，补齐后只有终审一步。
func TestPER0015CompanyLimits(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	draft, d := a.companyMove15(t)
	q := approvalAction(draft, "SUBMIT")
	a.reader.call(t, approvalPath+"preview", q, 409)
	seedMatrix12(t, a.approvalEnv, "co2")
	a.reader.call(t, approvalPath+"preview", q, 200)
	// 撤销目标公司经办权，原公司和本店授权仍然有效。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer"), hcmdirectgrant.ObjectID("org-co2")).OnlyX(ctx)
	rev := directRequest(t, a.fixture, a.userID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, rev)
	a.reader.call(t, approvalPath+"preview", q, 403)
	if db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("预览和撤权仍产生审批任务")
	}
}
