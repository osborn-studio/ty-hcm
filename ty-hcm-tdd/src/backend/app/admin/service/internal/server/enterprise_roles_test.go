// 企业角色服务沿用 Holo 目录标识，按带版本预览维护角色和业务模板。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
)

const definitions = "enterprise-roles"
const templates = definitions + "/template"

// enterpriseFixture 初始化单根和初始账套，登录账号只有经核准的管理身份。
func enterpriseFixture(t *testing.T) *fixture {
	t.Helper()
	f := bookFixture(t)
	bookOrgSample(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	return f
}

// TestEnterpriseDefinitions 预览才可新建。普通目录和兼容回查不能成为第二条写入入口。
func TestEnterpriseDefinitions(t *testing.T) {
	f := enterpriseFixture(t)
	if got := f.call(t, definitions, nil, 200); got["total"] != "4" {
		t.Fatal("企业预设缺项")
	}
	in := object{"action": "CREATE", "name": "门店店长", "code": "shop_lead", "description": "门店人员核对", "requestKey": rand.Text()}
	preview := f.call(t, definitions+"/preview", in, 200)
	in["guardVersion"] = preview["guardVersion"]
	saved := f.call(t, definitions+"/apply", in, 200)
	if saved["state"] != "DRAFT" || saved["code"] != "shop_lead" || saved["kind"] != "CUSTOM" {
		t.Fatal("自定义角色错误")
	}
	if f.call(t, definitions+"/apply", in, 200)["id"] != saved["id"] {
		t.Fatal("重复提交新建了角色")
	}
	f.call(t, "roles", object{"requestKey": rand.Text(), "data": object{"code": "extra", "name": "再次新建"}}, 403)
	if f.call(t, definitions, nil, 200)["total"] != "5" {
		t.Fatal("企业角色数量异常")
	}
}

// TestEnterpriseBoundaries 未开通企业、其他客户和缺失凭证均不能办理。
func TestEnterpriseBoundaries(t *testing.T) {
	f := bookFixture(t)
	f.call(t, definitions, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, definitions, nil, 403)
	bookOrgSample(t, f)
	roles := f.call(t, definitions, nil, 200)["items"].([]any)
	id := roles[0].(object)["id"]
	b, _ := secondCustomer(t, f)
	b.call(t, fmt.Sprintf("%s?roleId=%v", templates, id), nil, 404)
	b.call(t, definitions+"/preview", object{"id": id, "expectedVersion": "1", "action": "DISABLE", "reason": "跨企业", "requestKey": rand.Text()}, 404)
}

// TestEnterpriseTemplate 预设没有核准版本时不能用任意默认值替换。
func TestEnterpriseTemplate(t *testing.T) {
	f := enterpriseFixture(t)
	list := f.call(t, definitions, nil, 200)["items"].([]any)
	for _, row := range list {
		r := row.(object)
		view := f.call(t, fmt.Sprintf("%s?roleId=%v", templates, r["id"]), nil, 200)
		if view["role"].(object)["code"] != r["code"] || view["revision"] == "" || view["revision"] == nil {
			t.Fatal("模板未关联到角色版本")
		}
		in := object{"action": "RESTORE", "roleId": r["id"], "expectedVersion": r["version"], "requestKey": rand.Text(), "reason": "核准恢复", "revision": view["revision"]}
		f.call(t, templates+"/preview", in, 409)
	}
}

// TestEnterpriseOldLimit 企业共用权限必须走整批预览，不能从单账套授权入口改上限。
func TestEnterpriseOldLimit(t *testing.T) {
	f := enterpriseFixture(t)
	in := object{"action": "LIMIT", "roleId": 2, "requestKey": "old-limits"}
	f.call(t, allocationPreview, in, 410)
	f.call(t, allocationChange, in, 410)
}
