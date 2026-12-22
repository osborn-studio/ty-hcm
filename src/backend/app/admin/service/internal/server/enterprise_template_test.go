// 使用两套独立批准文件演练业务模板、预览和恢复，所有数据限定在隔离测试模式。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/roles"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// templateFixture 复用成员范围的核准目录，角色沿用真实稳定编号。
func templateFixture(t *testing.T) *fixture {
	t.Helper()
	f := enterpriseFixture(t)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.publish(t)
	return f
}

// roleView 同一角色的模板需按当前企业重取。
func (f *fixture) roleView(t *testing.T, id any) object {
	t.Helper()
	return f.call(t, fmt.Sprintf("%s?roleId=%v", templates, id), nil, 200)
}

// approvedRoleFile 模板审批与可转授目录分别核验。
func approvedRoleFile(t *testing.T, role object, version string, items []object) {
	t.Helper()
	row := object{"tenantId": 1, "roleId": role["id"], "code": role["code"], "kind": role["kind"], "version": version, "batch": "B0", "evidence": "review", "rules": items}
	data, err := json.Marshal([]object{row})
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "approved.json")
	ensure(t, os.WriteFile(path, data, 0600))
	t.Setenv("PLAT_ROLE_TEMPLATE_FILE", path)
}

// templateRequest 仅以前次获取的角色和目录版本提交变更。
func templateRequest(view object, action string, items any) object {
	row := view["role"].(object)
	return object{"roleId": row["id"], "expectedVersion": row["version"], "revision": view["revision"], "action": action,
		"reason": "按核准范围调整", "requestKey": rand.Text(), "rules": items}
}

// approveTemplate 先读取完整审批影响，再提交相同请求。
func (f *fixture) approveTemplate(t *testing.T, in object) object {
	t.Helper()
	p := f.call(t, templates+"/preview", in, 200)
	in["guardVersion"] = p["guardVersion"]
	result := f.call(t, templates+"/apply", in, 200)
	if result["guardVersion"] != p["guardVersion"] {
		t.Fatal("所确认的企业版本与预览不一致")
	}
	return result
}

// templateRule 排班查看以独立的两家门店为对象。
func templateRule() object {
	return object{"bookId": "1", "sourceVersion": "v1", "itemId": "view", "objectIds": []string{"a", "b"},
		"until": time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339)}
}

// TestEnterpriseHistory 编辑和重放不重复生成历史。初始化、重新登录不冲销企业修订。
func TestEnterpriseHistory(t *testing.T) {
	f := templateFixture(t)
	role := f.call(t, definitions+"?query=hcm:hr", nil, 200)["items"].([]any)[0].(object)
	approvedRoleFile(t, role, "approved1", []object{})
	v := f.roleView(t, role["id"])
	in := templateRequest(v, "EDIT", []object{templateRule()})
	result := f.approveTemplate(t, in)
	if result["books"] != "1" || len(result["after"].([]any)) != 1 {
		t.Fatal("未列出完整影响")
	}
	f.call(t, templates+"/apply", in, 200)
	in["reason"] = "同请求换内容"
	f.call(t, templates+"/apply", in, 409)
	f.checkReinit(t, role)
}

// checkReinit 初始化只能补齐缺失预设，不得冲销任何企业修订。
func (f *fixture) checkReinit(t *testing.T, role object) {
	t.Helper()
	ensure(t, roles.New(f.db.Client).EnsurePresets(t.Context(), 1))
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	changed := f.roleView(t, role["id"])
	if len(changed["history"].([]any)) != 1 || len(changed["current"].([]any)) != 1 || changed["defaultVersion"] != "approved1" {
		t.Fatal("历史或修订缺失")
	}
	f.approveTemplate(t, templateRequest(changed, "RESTORE", []object{}))
	saved := f.roleView(t, role["id"])
	if sizeOf(saved["current"]) != 0 || sizeOf(saved["history"]) != 2 {
		t.Fatal("恢复未保留历史")
	}
}

// sizeOf 兼容空数组字段在 ProtoJSON 中省略。
func sizeOf(v any) int {
	items, _ := v.([]any)
	return len(items)
}

// TestEnterpriseStale 核准变更、并发编辑和取消预览均不能隐式提交。
func TestEnterpriseStale(t *testing.T) {
	f := templateFixture(t)
	role := f.call(t, definitions+"?query=hcm:hr", nil, 200)["items"].([]any)[0].(object)
	rule := templateRule()
	approvedRoleFile(t, role, "a", []object{rule})
	v := f.roleView(t, role["id"])
	in := templateRequest(v, "RESTORE", v["defaults"])
	p := f.call(t, templates+"/preview", in, 200)
	in["guardVersion"] = p["guardVersion"]
	if sizeOf(f.roleView(t, role["id"])["history"]) != 0 {
		t.Fatal("未确认就已写入")
	}
	approvedRoleFile(t, role, "b", []object{rule})
	f.call(t, templates+"/apply", in, 409)
	v = f.roleView(t, role["id"])
	left := templateRequest(v, "RESTORE", v["defaults"])
	left["guardVersion"] = f.call(t, templates+"/preview", left, 200)["guardVersion"]
	f.approveTemplate(t, templateRequest(v, "EDIT", []object{rule}))
	f.call(t, templates+"/apply", left, 409)
}
