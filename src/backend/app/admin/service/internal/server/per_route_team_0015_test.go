// 使用实际双店目录，分别核对调动、兼岗和支援的经办、接收与审批。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// receptionItems15 仅授予接收人四种核准字段，收件时不能读取整份任职。
func receptionItems15(items []object, form string) []object {
	fields := object{"name": []string{"read"}, "staffNo": []string{"read"}, "position": []string{"read"}, "date": []string{"read"}}
	p := object{"fields": fields, "states": []string{"PENDING"}, "flow": "confirm", "node": "receive"}
	key := form + "_receive"
	return append(items, object{"id": "per." + key, "resource": "personnel", "action": key, "name": "接收" + form, "objects": items[0]["objects"], "profile": p})
}

// routeItems15 接收和重派使用各自的手续，审批不得代替重派。
func routeItems15(items []object) []object {
	items = policyActions11(loanItems(items))
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"read"}}
	recover := object{"fields": fields, "states": []string{"PENDING", "BLOCKED"}, "flow": "confirm", "node": "receive"}
	takeover := object{"fields": fields, "states": []string{"DRAFT"}, "flow": "confirm", "node": "takeover"}
	items = append(items, object{"id": "per.transfer_takeover", "resource": "personnel", "action": "transfer_takeover", "name": "调动接手", "objects": items[0]["objects"], "profile": takeover})
	items = append(items, object{"id": "per.transfer_withdraw", "resource": "personnel", "action": "transfer_withdraw", "name": "撤回调动", "objects": items[0]["objects"], "profile": approvalProfile("withdraw", fields)})
	items = append(items, object{"id": "per.transfer_recover", "resource": "personnel", "action": "transfer_recover", "name": "重派接收", "objects": items[0]["objects"], "profile": recover})
	return moveCompanies15(items)
}

// routeTeam15 正式建立原雇佣、接收店、资料版及两个配置账号。尚未发布异动规则。
func routeTeam15(t *testing.T) *transferEnv {
	t.Helper()
	return routeCatalog15(t, routeItems15)
}

// routeCatalog15 保留双店、主职和资料版准备，只替换合成授权目录。
func routeCatalog15(t *testing.T, items func([]object) []object) *transferEnv {
	t.Helper()
	x := approvalAt(t, items, "4001")
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(ctx)
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 16, 0, 0, 0, 0, time.UTC)
	a := &transferEnv{termEnv: &termEnv{x, day, "", id}}
	// 原主职在上月初生效，本次异动在同月十六日。
	a.history(t)
	priorRosterSample(t, x, day.AddDate(0, 0, -15))
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	a.receivingOrg(t)
	(matrixRecord12{4002, "INDEPENDENT", per.InitialFieldMatrix()}).save(t, x)
	a.allowPeriod(t, "", "")
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	return a
}

// routeGrants15 接收只授给目标店，终审核对原店和目标店各自的完整范围。
func (a *transferEnv) routeGrants15(t *testing.T, form string) object {
	t.Helper()
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, form, store)
		a.transferGrant(t, a.account, form+"_approve", store)
	}
	return a.transferGrant(t, a.account, form+"_receive", "b")
}

// crossRule15 原有跨店夹具按接收、终审两步实际发布，不省略任何一侧的原审批权限。
func (a *transferEnv) crossRule15(t *testing.T, form, target string) object {
	t.Helper()
	a.transferGrant(t, a.account, form+"_receive", target)
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	rule := q["change"].(object)["rule"].(object)
	rule["nodes"] = append(rule["nodes"].([]object), object{"mode": "PERSON", "personKey": "m2"})
	return q
}

// receive15 接收确认不会提前批准，原断言在终审步骤照常核对。
func (a *transferEnv) receive15(t *testing.T, row object) object {
	t.Helper()
	result := approvalConfirm(t, a.checker, approvalAction(row, "APPROVE"))
	if result["state"] != "PENDING" || result["transferFrom"] != nil || result["transferTo"] != nil {
		t.Fatal("接收后未保持待审，或越权返回了完整任职")
	}
	return result
}
