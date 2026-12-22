// 身份更正使用拟生效前后的别名同时约束审批。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// TestPERResolutionAliasApproval 两个账号涉及相同拟合并人员时必须回避。
func TestPERResolutionAliasApproval(t *testing.T) {
	current := map[string]string{"old": "keep"}
	aliases, err := ResolutionAliases(current, "donor", "keep", "MERGE")
	if err != nil || len(current) != 1 || aliases["donor"] != "keep" {
		t.Fatal("未独立生成映射", err)
	}
	who := flow.Actor{MemberID: 3, BindingID: 4, PersonKey: "keep"}
	c := flow.Candidate{Principal: who, Assignee: who, PrincipalAllowed: true, AssigneeAllowed: true}
	r := flow.Resolution{TenantID: 1, BookID: 1, BusinessCode: "PER", NodeCode: "approve", ScopeKey: "store", OwnerKey: "donor", SubmitterKey: "donor", At: time.Now(), Candidates: []flow.Candidate{c}}
	// 未涉及合并的另一账号原本具备资格。
	if yes, err := per.IndependentResolution(r, current); err != nil || len(yes.Candidates) != 1 {
		t.Fatal("未建立独立对照", err)
	}
	if no, _ := per.IndependentResolution(r, aliases); len(no.Candidates) != 0 {
		t.Fatal("别名绕过回避")
	}
	split, err := ResolutionAliases(aliases, "keep", "donor", "SPLIT")
	if err != nil || len(split) != 1 || split["old"] != "keep" || len(aliases) != 2 {
		t.Fatal("拆分不得删除其他历史别名")
	}
}

// TestPERResolutionAliasConflict 不允许引入环、更长的链或反向拆错。
func TestPERResolutionAliasConflict(t *testing.T) {
	for _, prior := range []map[string]string{{"a": "b"}, {"b": "c"}, {"c": "a"}, {"c": "c"}, {"x": " "}} {
		if _, err := ResolutionAliases(prior, "a", "b", "MERGE"); err == nil {
			t.Fatal("接受非法映射", prior)
		}
	}
	if _, err := ResolutionAliases(map[string]string{"a": "b"}, "c", "a", "SPLIT"); err == nil {
		t.Fatal("错误拆分")
	}
}
