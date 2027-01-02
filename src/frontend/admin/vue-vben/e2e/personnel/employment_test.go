// 图 22～48 第二组可选环境。只通过正式授权、发布、入职提交与独立核对准备在职样本。
package server_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// employmentCatalog 交接写权与原经办授权放在同一项目中。
func employmentCatalog(rows []object) []object {
	for _, item := range rows {
		if item["action"] == "handle" {
			fields := item["profile"].(object)["fields"].(object)
			fields["handover"] = []string{"read", "write"}
			fields["exitReason"] = []string{"read"}
			// 仅按日调薪对照环境额外授权，常规异动验收仍核对历史工资不可见。
			if matrixEnabled() && os.Getenv("PER_CHECK_DAYS") == "1" {
				fields["history.salary"] = []string{"read"}
			}
		}
	}
	if matrixEnabled() {
		return formalExitCatalog52(pairCatalog29(matrixCatalog(rows)))
	}
	return browserExitCatalog(formalExitCatalog52(pairCatalog29(moveCatalog44(rows))))
}

// employmentSetup 建立同店、跨店和独立确认业务资格。
func employmentSetup(t *testing.T, x *formal0037, second *fixture) {
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	a := &formalMove7{formal0037: x, entry: day, officer: second}
	employmentGrants(t, a)
	if matrixEnabled() {
		matrixRoles(t, a)
	}
}

// employmentGrants 经办、接收、终审和生效分别使用独立人员。
func employmentGrants(t *testing.T, a *formalMove7) {
	for _, store := range []string{"a", "b"} {
		a.grant7(t, a.reader, "secondment", store)
		a.grant7(t, a.checker, "secondment_approve", store)
		a.grant7(t, a.officer, "secondment_execute", store)
	}
	a.rule7(t, "secondment", "receiver")
	// 同一家公司内的变更和离职。
	// 人工环境复用返聘样本的离职授权与流程。
	if !intakeEnabled() {
		for _, action := range []string{"exit", "reschedule_exit", "cancel_exit"} {
			if roundNeedsTerm(action) {
				roundGrant(t, a.formal0037, action)
				continue
			}
			a.grant7(t, a.reader, action, "a")
		}
		a.grant7(t, a.checker, "exit_approve", "a")
	}
	for _, action := range []string{"pay_change", "relation_change", "regularize"} {
		a.grant7(t, a.reader, action, "a")
	}
	for _, action := range []string{"term_approve", "pay_approve"} {
		a.grant7(t, a.checker, action, "a")
	}
	a.grant7(t, a.officer, "term_execute", "a")
	a.grant7(t, a.officer, "confirm_exit", "a")
	a.rule7(t, "term", "")
	// 返聘样本已发布相同规则，退回和撤回仍独立授予。
	if !intakeEnabled() {
		a.publishExitRule52(t, "co1")
	}
	browserExitGrants(t, a)
	roundExitReady(t, a)
}

// employmentStaff 独立走完送审、核验报到和生效，双方各自有原始入职修订。
func employmentStaff(t *testing.T, x *formal0037) {
	employmentSupervisor(t, x)
	first := x.employ0037(t, formalApplicant0037{Name: "合成归档甲", Card: "000012345678"})
	roundOpening(t, x, first)
	x.employ0037(t, formalApplicant0037{Name: "合成归档乙", Company: "co2", Card: "000012345678"})
	x.employ0037(t, formalApplicant0037{Name: "合成异动员"})
	if matrixEnabled() {
		matrixEmployees(t, x)
		return
	}
	job := x.employ0037(t, formalApplicant0037{Name: "合成离职员"})
	roundExitSample(x, job)
}

// employmentOffice 两家公司都在一店任职，二店作为临时接收门店。
func employmentOffice(t *testing.T, x *formal0037) *formalMove7 {
	if os.Getenv("PER_LIFECYCLE") != "1" && !branchEnabled() {
		return openingOtherShop(t, x, "co2")
	}
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	a := &formalMove7{formal0037: x, entry: day}
	employmentStore(t, x)
	return a
}

// employmentClock 仅在独立测试进程推进公司日历，不改变系统时间。
func employmentClock(t *testing.T, x *formal0037, root string) {
	marker := filepath.Join(root, "next-day")
	if _, err := os.Stat(marker); err != nil {
		return
	}
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	a := &formalMove7{formal0037: x, entry: day}
	browserExitDay(t, a)
	browserExitCut(t, x)
	ensure(t, os.Rename(marker, filepath.Join(root, "advanced")))
}

// employmentStore 乙公司在一店已用第二岗位，二店必须采用独立的第三岗位。
func employmentStore(t *testing.T, x *formal0037) {
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	db.OrgUnit.Create().SetID(4002).SetTenantID(1).SetParentID(parent).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4002).SetCode("post3").SetName("接收岗位").SetStatus("ON").ExecX(ctx)
	// 门店在本账套有效，两个公司的现有雇佣关系保持不变。
	day, start := entryOriginDay(t, x.book.TimeZone)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4002).SetParentID(int64(parent)).SetKind("STORE").SetName("二店").SetCode("S2").SetStatus("ON").
		SetApprovalID("org-S2").SetEvidence("组织版本核准").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start).ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(x.book.ID).SetOrgID(4002).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
}

// employmentSupervisor 甲乙公司共用一位上级，正式补录第二家公司任职及工号。
func employmentSupervisor(t *testing.T, x *formal0037) {
	x.secondCompany0037(t)
	x.manager0037(t)
	x.secondPolicy0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co2", "enabledFrom": x.day})
	current := openingRow60(openingSpec60{"0008", "co1", "post1", "6800.00", "2020-01-02"})
	other := openingRow60(openingSpec60{"0009", "co2", "post2", "4275.00", "2022-06-15"})
	sent := submitSupplement60(t, x, supplementFile60(t, current, other))
	reviewSupplement60(t, x, sent)
}
