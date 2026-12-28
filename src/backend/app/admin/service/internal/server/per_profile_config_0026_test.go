// 切换后的空库仅准备组织和角色，使用两名登录用户发布资料更正规则。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// profileCatalog26 给经办人、独立审批人各自完整的资料权限，不从发单推导。
func profileCatalog26(items []object) []object {

	// 扩展既有审批人对资料更正的独立字段授权，不改变发单与接收权限。
	for _, row := range items {
		if row["action"] == "approve" {
			fields := row["profile"].(object)["fields"].(object)
			fields["name"], fields["identity.kind"] = []string{"read"}, []string{"read"}
			fields["identity.number"], fields["identity.photo"] = []string{"read"}, []string{"original"}
			fields["changeProof"] = []string{"original"}
		}
	}
	fields := object{"name": []string{"read", "write"}, "identity.kind": []string{"read", "write"}, "identity.number": []string{"read", "write"}, "identity.photo": []string{"original", "write"}, "changeProof": []string{"original", "write"}}
	p := object{"fields": fields, "states": []string{"ACTIVE"}, "flow": "submit", "node": "submit"}
	return append(items, object{"id": "per.identity_edit", "resource": "personnel", "action": "identity_edit", "name": "申请更正身份", "profile": p, "objects": items[len(items)-1]["objects"]})
}

// profileRule26 按正式流程发布独立更正规则。
func profileRule26(t *testing.T, x *formal0037) string {
	t.Helper()
	key, _ := profileRuleGrant26(t, x)
	return key
}

// profileRuleGrant26 同时返回经办直授，供撤权后重查用例收回原授权。
func profileRuleGrant26(t *testing.T, x *formal0037) (string, object) {
	t.Helper()
	grant := perDirect(t, x.fixture, x.maker.User.UserID, "identity_edit")
	q := x.routeConfig11(t, "profile", routeSteps11(""))
	q.Draft.Key = "PER-PROFILE-" + strings.TrimPrefix(q.Draft.Key, "PER-")
	x.confirmDraft11(t, x.maker, x.checkerHR, q)
	return q.Draft.Key, grant
}

// TestPER0026FormalRule 资料更正独立核准一步，不能套入职、合拆、接收店或二级审批。
func TestPER0026FormalRule(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	db, ctx := x.db.Client, x.ctx
	before := db.HcmRevision.Query().CountX(ctx)
	key := profileRule26(t, x)
	// 只认实际核准的规则，配置本身不得生成业务件。
	r := db.HcmFlowRule.Query().Where(hcmflowrule.FormKey("profile"), hcmflowrule.RuleKey(key)).OnlyX(ctx)
	var steps []flow.Node
	ensure(t, json.Unmarshal(r.Nodes, &steps))
	if len(steps) != 1 || steps[0].Action != "approve" || steps[0].PersonKey != "m2" || db.HcmRevision.Query().CountX(ctx) != before || db.HcmPerEmployment.Query().ExistX(ctx) {
		t.Fatal("资料更正规则未独立冻结或出现虚假前件")
	}
	if _, err := flow.PersonnelActions("profile", 2); err == nil {
		t.Fatal("资料更正不能增加审批步骤")
	}
}
