// 图 42～44 扩展验收。只在单独的异动测试账套准备员工、岗位、审批及取消资格。
package server_test

import (
	"fmt"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
)

// matrixEnabled 不改变入职、资料和离职验收的原始人数。
func matrixEnabled() bool {
	return os.Getenv("PER_LIFECYCLE") == "1" && os.Getenv("PER_MOVE_MATRIX") == "1"
}

// matrixCatalog 独立给出晋升、调入接收、退回和取消复核资格。
func matrixCatalog(rows []object) []object {
	rows = reservationCatalog44(rows)
	stores := rows[0]["objects"].([]object)
	rows = moveCatalogAdd(rows, stores, "term_return", approvalProfile("return", moveFields7("term")))
	for _, action := range []string{"term_cancel", "term_cancel_confirm"} {
		rows = moveCatalogAdd(rows, stores, action, moveExec7("term"))
	}
	return rows
}

// matrixEmployees 所有新员工均从正式发单、原件核验和报到产生。
func matrixEmployees(t *testing.T, x *formal0037) {
	x.employ0037(t, formalApplicant0037{Name: "合成转正员", TrialDays: 3})
	for _, name := range []string{"晋升", "调岗", "调店", "用工", "支援", "兼岗", "跨司", "撤回", "取消"} {
		x.employ0037(t, formalApplicant0037{Name: "合成" + name + "员"})
	}
}

// matrixRoles 每种动作按本人身份和实际办理范围从正式授权发放。
func matrixRoles(t *testing.T, a *formalMove7) {
	for _, scope := range []string{"a", "b", "org-co1", "org-co2"} {
		a.grant7(t, a.reader, "transfer", scope)
		a.grant7(t, a.checker, "transfer_approve", scope)
		a.grant7(t, a.officer, "transfer_execute", scope)
	}
	for _, action := range []string{"promote", "term_withdraw", "term_cancel"} {
		a.grant7(t, a.reader, action, "a")
	}
	a.grant7(t, a.checker, "term_return", "a")
	a.grant7(t, a.officer, "term_cancel_confirm", "a")
	a.rule7(t, "transfer", "receiver")
	a.rule48(t, "co2", "")
}

// matrixDirectory 一店同公司增设岗位，二店作为跨店调入和支援目标。
func matrixDirectory(t *testing.T, a *formalMove7, receiver *fixture) {
	db, ctx := a.db.Client, a.ctx
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post4").SetName("合成领班").SetStatus("ON").ExecX(ctx)
	a.grant7(t, a.reader, per.ConfigLoad, "b")
	a.grant7(t, a.checker, per.ConfigConfirm, "b")
	// 岗位目录按发单范围查询，二店须另授该店目录读取依据。
	a.grant7(t, a.reader, "entry", "b")
	a.grant7(t, receiver, "transfer_receive", "b")
	matrixPosition(t, a, 4001, "post4")
	matrixPosition(t, a, 4002, "post3")
	a.nextGroup47(t, a.entry)
	duty := dutyBody44("co1")
	duty["worksite"] = "S2"
	a.publish7(t, 4002, "DUTY", duty)
	a.publish7(t, 4002, "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	matrixTransferPay(t, a)
}

// matrixPosition 按本店实际岗位和组织版本分别双人核准岗位及编制。
func matrixPosition(t *testing.T, a *formalMove7, store int64, key string) {
	db, ctx := a.db.Client, a.ctx
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(store)).OnlyIDX(ctx)
	pos := db.Position.Query().Where(position.Code(key)).OnlyIDX(ctx)
	quota := "quota-" + key
	post := object{"orgVersionId": org, "positionKey": key, "employerKey": "co1", "departmentId": store, "quotaKey": quota, "positionId": pos, "locationKey": fmt.Sprint("S", store-4000), "rosterRevision": 1}
	a.publish45(t, endPolicy45{store, "POST", "matrix-post-" + key, post})
	id := db.HcmPerPostVersion.Query().Where(hcmperpostversion.PositionKey(key)).OnlyIDX(ctx)
	a.publish45(t, endPolicy45{store, "CAPACITY", "matrix-capacity-" + key, object{"positionKey": key, "postId": id, "quotaKey": quota, "rosterRevision": 1, "limit": 8}})
}

// matrixTransferPay 原工资政策只覆盖一店。调入二店选择独立的同币种月薪组合，支援仍沿用派出岗。
func matrixTransferPay(t *testing.T, a *formalMove7) {
	duty := dutyBody44("co1")
	duty["group"], duty["worksite"] = "pay4", "S2"
	a.publish45(t, endPolicy45{4002, "DUTY", "duty-shop-transfer", duty})
	pay := object{"group": "pay4", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1}
	a.publish45(t, endPolicy45{4002, "PAYROLL", "pay-shop-transfer", pay})
}
