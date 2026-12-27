// 验证服务端配置命令从真实会话、选账、个人直授到同事务受理和撤权回查。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// policyCatalog11 分别登记准备和核对。沿用已核准的真实组织目录及独立动作授权。
func policyCatalog11(items []object) []object {
	items[0]["objects"].([]object)[0]["key"] = "4001"
	items = approvalItems(items)
	for _, act := range []string{per.ConfigLoad, per.ConfigConfirm} {
		p := object{"states": []string{"STATELESS"}, "fields": object{"config": []string{"write"}}}
		if act == per.ConfigConfirm {
			p = object{"states": []string{"REQUESTED"}, "flow": "confirm", "node": "config", "fields": object{"config": []string{"read"}}}
		}
		items = append(items, object{"id": "per." + act, "name": "配置" + act, "resource": "personnel", "action": act, "profile": p, "objects": items[0]["objects"]})
	}
	return items
}

// configActor11 使用合成账号独立登录，调用被测内部服务端命令，不增加对外路由。
func configActor11(t *testing.T, f *fixture) directory.SelfAccess {
	t.Helper()
	auth := identity.New(f.db.Client, f.key)
	auth.EnableBookSelection()
	token, err := auth.Login(t.Context(), f.login["username"].(string), f.login["password"].(string))
	ensure(t, err)
	a, err := auth.Resolve(t.Context(), token.Access)
	ensure(t, err)
	if a.Admin || a.BookID == 0 {
		t.Fatal("未取得独立业务账套身份")
	}
	return directory.SelfAccess{User: a, Store: roles.New(f.db.Client)}
}

// configDraft11 用真实门店和账套日期构造规则，未出现人员资料。
func configDraft11(t *testing.T, a *approvalEnv) directory.PolicyCommand {
	t.Helper()
	body, err := json.Marshal(object{"schemaVersion": 1, "subtype": "ENTRY", "companyKey": "co1", "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "B", "columns": []string{"name"}, "checkVersion": 1, "signature": strings.Repeat("a", 64)})
	ensure(t, err)
	return directory.PolicyCommand{Request: rand.Text(), Draft: &perstore.PolicyDraft{Kind: "TEMPLATE", Key: "import-11", Revision: 1, From: "2028-01-01", Proof: "proof", Spec: body}}
}

// TestPER0011AuthenticatedPolicy 真实分工下各自重试都只读原回执，撤权后不可再读回。
func TestPER0011AuthenticatedPolicy(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad))
	grant := perDirect(t, f, a.account, per.ConfigConfirm)
	onboardFixture(t, a)
	maker, checker := configActor11(t, a.reader), configActor11(t, a.checker)
	draft := configDraft11(t, a)
	configDenied11(t, checker, draft)
	receipt := configTwice11(t, maker, draft)
	review11(t, a, receipt, grant)
}

// configTwice11 原请求相同只能产生一份受理。
func configTwice11(t *testing.T, s directory.SelfAccess, q directory.PolicyCommand) int64 {
	t.Helper()
	first, err := s.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	replay, err := s.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	if first.ID <= 0 || first.ID != replay.ID {
		t.Fatal("重试更换受理原号")
	}
	return first.ID
}

// review11 原确认和回读都要按独立核对权限再判。撤销后同请求也拒绝。
func review11(t *testing.T, a *approvalEnv, id int64, grant object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := db.HcmPerPolicy.Query().Where(hcmperpolicy.ID(id), hcmperpolicy.State("REQUESTED")).OnlyX(ctx)
	q := directory.PolicyCommand{Request: rand.Text(), Decision: &perstore.PolicyDecision{ID: id, Kind: v.Kind, Key: v.PolicyKey, Revision: v.RevisionNo, Version: v.Version, Digest: v.Digest}}
	configDenied11(t, configActor11(t, a.reader), q)
	checker := configActor11(t, a.checker)
	if configTwice11(t, checker, q) != id {
		t.Fatal("核准原件被替换")
	}
	// 仅此两项配置命令以及原审批事件允许持久化。
	if db.HcmCommand.Query().Where(hcmcommand.ActionCodeHasPrefix("PER_CONFIG_")).CountX(ctx) != 2 {
		t.Fatal("重复写入")
	}
	revokePolicy11(t, a, grant)
	configDenied11(t, checker, q)
	if got := db.HcmPerPolicy.GetX(ctx, id); got.State != "CONFIRMED" || got.Version != 2 {
		t.Fatal("撤权或重试改写已核版")
	}
}

// revokePolicy11 只撤销独立核对项，保留业务授权和选账会话。
func revokePolicy11(t *testing.T, a *approvalEnv, grant object) {
	t.Helper()
	rev := directRequest(t, a.fixture, a.account, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, rev)
}

// configDenied11 无授权拒绝不能同时返回原号。
func configDenied11(t *testing.T, s directory.SelfAccess, q directory.PolicyCommand) {
	t.Helper()
	if v, err := s.ConfigurePolicy(t.Context(), q); v != nil || err == nil {
		t.Fatalf("授予不符却返回 %v", v)
	}
}
