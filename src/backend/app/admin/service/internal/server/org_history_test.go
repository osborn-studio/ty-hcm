// 组织版本沿用唯一 Holo 编号，在企业开通和全部账套授权后才可访问。
package server_test

import "testing"

const treeRoute = "enterprise-org/tree"

// TestOrgHistoryAccess 旧目录缺少核准资料时明确返回通用模式，未开通不能读取。
func TestOrgHistoryAccess(t *testing.T) {
	t.Setenv("PLAT_ORG_APPROVAL_FILE", "")
	f := bookFixture(t)
	f.call(t, treeRoute, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, treeRoute, nil, 403)
	bookOrgSample(t, f)
	out := f.call(t, treeRoute, nil, 200)
	if out["managed"] != false || sizeOf(out["approvals"]) != 0 {
		t.Fatal("无核准目录虚构了组织版本")
	}
}
