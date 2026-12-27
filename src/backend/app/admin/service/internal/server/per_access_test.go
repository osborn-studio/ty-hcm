// 从企业开户到授权撤销，始终通过同一真实选账会话核验。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// perCapabilitiesPath 仅在选账模式发布。
const perCapabilitiesPath = "enterprise-personnel/capabilities"

// perFixture 沿用核准门店目录，给名册和提交各自独立的字段与流程条件。
func perFixture(t *testing.T) *fixture {
	t.Helper()
	return personnelFixture(t, nil)
}

// personnelFixture 在原有目录基础上为特定场景补充独立核准的测试项目。
func personnelFixture(t *testing.T, extra func([]object) []object) *fixture {
	t.Helper()
	c := allocationCase{fixture: approvedEnterprise(t)}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	stores := items[0]["objects"]
	// 目录保留两家门店，只有明确授权的对象可见。
	roster := object{"fields": object{"staffNo": []string{"read"}, "name": []string{"masked"}}, "states": []string{"STATELESS"}}
	entry := object{"fields": object{"staffNo": []string{"write"}, "name": []string{"write"}}, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
	match := object{"fields": object{"personNo": []string{"masked"}, "name": []string{"masked"}}, "states": []string{"STATELESS"}}
	c.source["items"] = append(items,
		object{"id": "per.pending", "resource": "personnel", "action": "pending", "name": "身份待核查询", "objects": stores, "profile": match},
		object{"id": "per.match", "resource": "personnel", "action": "match", "name": "人员查重", "objects": stores, "profile": match},
		object{"id": "per.roster", "resource": "personnel", "action": "roster", "name": "名册查看", "objects": stores, "profile": roster},
		object{"id": "per.entry", "resource": "personnel", "action": "entry", "name": "办理入职", "objects": stores, "profile": entry})
	// 原有目录默认不追加新的字段及动作。
	if extra != nil {
		c.source["items"] = extra(c.source["items"].([]object))
	}
	c.publish(t)
	return c.fixture
}

// perDirect 给指定合成成员核准一项独立动作。
func perDirect(t *testing.T, f *fixture, id any, action string) object {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	q["itemId"] = "per." + action
	// 尚未建档的经办和核对人依靠独立批准提供管理服务。
	grantDocument(t, directApproval(t, f, q))
	return directCommit(t, f, q)
}

// TestPER0012ConfigCapabilities 在同一登录会话中独立授予和撤销准备、核对，能力提示仅含当前门店。
func TestPER0012ConfigCapabilities(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	user := perLoginHTTP(t, f, login)
	// 保留无关业务授权，不因选账资格消失而掩盖单项撤权。
	for _, action := range []string{per.ConfigLoad, per.ConfigConfirm} {
		grant := perDirect(t, f, id, action)
		checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), action)
		revoke := directRequest(t, f, id, "REVOKE")
		revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
		directCommit(t, f, revoke)
		user.call(t, perCapabilitiesPath, nil, 403)
	}
}

// TestPERAccessRevoke 保留普通业务授权以独立验证旧会话和续期无法越过人员撤权。
func TestPERAccessRevoke(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	receipt := perDirect(t, f, id, "roster")
	a := *f
	a.token = ""
	tokens := a.call(t, "login", login, 200)
	a.token = tokens["access_token"].(string)
	checkPERProjection(t, a.call(t, perCapabilitiesPath, nil, 200), "roster")
	// 撤权后同一身份仍可选账，人员入口必须重新拒绝。
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, f, revoke)
	a.call(t, perCapabilitiesPath, nil, 403)
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	a.token = a.call(t, "refresh-token", renew, 200)["access_token"].(string)
	a.call(t, perCapabilitiesPath, nil, 403)
}

// checkPERProjection 严格检查可返回的字段、门店及失效时刻。
func checkPERProjection(t *testing.T, out object, action string) {
	t.Helper()
	items, ok := out["items"].([]any)
	// 不允许额外返回任何其他门店。
	if !ok || len(items) != 1 || len(out) != 1 {
		t.Fatal("授权投影必须恰好一项，禁止泄露其他范围")
	}
	row := items[0].(object)
	// 按白名单检查投影。
	if len(row) != 3 || row["action"] != action || row["objectId"] != "a" {
		t.Fatal("权限动作、门店或输出字段不正确")
	}
	// 校验期限可解析且仍有效。
	until, err := time.Parse(time.RFC3339, row["until"].(string))
	ensure(t, err)
	if !until.After(time.Now()) {
		t.Fatal("返回失效授权")
	}
}
