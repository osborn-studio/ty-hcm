// 跨角色复制必须使用另建的企业草稿，且不影响原有身份关联。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestEnterpriseCopy 两个不同编码分别建第五、六个角色。复制不是成员分配。
func TestEnterpriseCopy(t *testing.T) {
	f := templateFixture(t)
	base := f.call(t, definitions+"?query=hcm:hr", nil, 200)["items"].([]any)[0].(object)
	f.approveTemplate(t, templateRequest(f.roleView(t, base["id"]), "EDIT", []object{templateRule()}))
	a := bookRoleAction(t, f, object{"action": "CREATE", "name": "门店店长", "code": "chief", "description": "门店管理"})
	dest := bookRoleAction(t, f, object{"action": "CREATE", "name": "薪酬专员", "code": "pay-assist", "description": "核对已核准事项"})
	if sizeOf(f.roleView(t, a["id"])["current"]) != 0 || f.call(t, definitions, nil, 200)["total"] != "6" {
		t.Fatal("空白角色创建不符合预期")
	}
	src := f.roleView(t, base["id"])
	view := f.roleView(t, dest["id"])
	bad := templateRequest(view, "RESTORE", src["copyable"])
	f.call(t, templates+"/preview", bad, 409)
	f.copyCheck(t, view, src)
	f.checkDraft(t, dest)
}

// copyCheck 不允许请求携带来源没有的其他动作或以同名源替代实际来源。
func (f *fixture) copyCheck(t *testing.T, dest, source object) {
	t.Helper()
	rule := templateRule()
	rule["itemId"] = "review"
	in := templateRequest(dest, "COPY", []object{rule})
	in["sourceId"] = source["role"].(object)["id"]
	in["sourceRevision"] = source["revision"]
	f.call(t, templates+"/preview", in, 403)
	in["rules"] = source["copyable"]
	in["requestKey"] = rand.Text()
	f.approveTemplate(t, in)
}

// checkDraft 业务模板绝不复制角色关系、个人授权或管理权限。
func (f *fixture) checkDraft(t *testing.T, dest object) {
	t.Helper()
	id := uint32(dest["id"].(float64))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	current := f.roleView(t, id)
	if current["role"].(object)["state"] != "DRAFT" || sizeOf(current["current"]) != 1 || sizeOf(current["history"]) != 1 {
		t.Fatal("复制草稿或权限版本丢失")
	}
	if db.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(id))).ExistX(ctx) || db.MembershipRole.Query().Where(membershiprole.RoleID(id)).ExistX(ctx) {
		t.Fatal("复制继承了成员")
	}
	row := current["role"].(object)
	enabled := bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": row["version"]})
	if enabled["state"] != "ENABLED" || enabled["kind"] != "CUSTOM" {
		t.Fatal("未独立启用自定义角色")
	}
	if got := f.call(t, fmt.Sprint(definitions, "?query=pay-assist"), nil, 200); got["total"] != "1" {
		t.Fatal("启用后未查到")
	}
}

// TestEnterpriseLostContext 切换账套后重新选回总账套也不得沿用旧的预览。
func TestEnterpriseLostContext(t *testing.T) {
	f := bookFixture(t)
	cfg := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.publish(t)
	child := f.call(t, "books", bookPayload(cfg[0], "branch"), 200)
	view := f.roleView(t, 3)
	in := templateRequest(view, "EDIT", []object{templateRule()})
	in["guardVersion"] = f.call(t, templates+"/preview", in, 200)["guardVersion"]
	f.token = f.call(t, "books/select", object{"bookId": child["id"]}, 200)["access_token"].(string)
	f.call(t, definitions, nil, 403)
	f.call(t, templates+"/apply", in, 403)
	f.token = f.call(t, "books/select", object{"bookId": "1"}, 200)["access_token"].(string)
	f.call(t, templates+"/apply", in, 409)
	if sizeOf(f.roleView(t, 3)["history"]) > 0 {
		t.Fatal("失效预览已写入")
	}
}
