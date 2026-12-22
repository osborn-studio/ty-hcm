// 新增负责人、审计故障和并发均使用隔离企业真实 HTTP 请求。
package server_test

import (
	"bytes"
	"context"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"

	"encoding/json"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// uxClerk 给申请人授予用户目录只读，不授予组织后台写权。
func uxClerk(t *testing.T, x *orgFixture) *fixture {
	var permission any
	for _, item := range x.call(t, "permissions?all=true", nil, 200)["items"].([]any) {
		if item.(object)["code"] == "directory:user:read" {
			permission = item.(object)["id"]
		}
	}
	draft := bookRoleAction(t, x.fixture, object{"action": "CREATE", "name": "负责人查询", "code": "ux_read", "description": "允许查看用户目录"})
	role := bookRoleAction(t, x.fixture, object{"action": "ENABLE", "id": draft["id"], "expectedVersion": draft["version"]})
	row := memberEntry(t, x.fixture, "roles", role["id"])
	x.putDirectory(t, fmt.Sprint("roles/", role["id"]), dirUpdate(row, "permissionIds", []any{permission}), 200)
	in := editorInput(t, x.fixture)
	account := in["directory"].(object)["data"].(object)
	account["roleIds"] = []any{role["id"]}
	x.call(t, editorPath+"/preview", in, 200)
	id := x.call(t, editorPath+"/apply", in, 200)["id"]
	workGrant(t, x, id, "create")
	workGrant(t, x, id, "submit")
	return directLogin(t, x.fixture, object{"username": account["username"], "password": account["password"], "grant_type": "password"})
}

// TestOrgUXOwnerCreateLeader 首个下级带负责人、独立审批、不会自动获得新组织资格。
func TestOrgUXOwnerCreateLeader(t *testing.T) {
	x := workBaseline(t, false)
	workEvidence(t, "CREATE")
	a := uxClerk(t, x)
	id, b := workAccount(t, x, "m2", "approve")
	workPublish(t, x, "CREATE")
	q := workDraft(x)
	org := q["form"].(object)["organization"].(object)
	org["parentId"], org["kind"], org["name"], org["brand"], org["leaderId"] = 1, "DEPARTMENT", "首个部门", "", id
	workThrough(t, a, b, q)
	tree := x.call(t, treeRoute, nil, 200)["items"].([]any)
	if len(tree) != 2 || tree[1].(object)["node"].(object)["leaderId"] != id {
		t.Fatal("新增负责人未回读")
	}
	if sizeOf(a.call(t, workflowRoot+"desk", nil, 200)["forms"]) != 1 {
		t.Fatal("新增组织越权")
	}
}

// TestOrgUXOwnerNoCandidateAccess 无用户读取权限不能猜测负责人编号。
func TestOrgUXOwnerNoCandidateAccess(t *testing.T) {
	p := workSetup(t)
	q := workDraft(p.orgFixture)
	q["form"].(object)["organization"].(object)["leaderId"] = p.handlerID
	p.owner.call(t, workflowRoot+"change", q, 403)
}

// TestOrgUXOwnerClear 明确清空保留原名称和昨日历史。
func TestOrgUXOwnerClear(t *testing.T) {
	x := orgScenario(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	x.db.Client.OrgUnit.UpdateOneID(2).SetLeaderID(1).ExecX(ctx)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "leaderId", 0)
	q["clearLeader"] = true
	x.call(t, uxPreview, q, 200)
	x.call(t, uxApply, q, 200)
	v := x.find(t, float64(2), x.today)["node"].(object)
	if v["leaderId"] != float64(0) || v["name"] != "品牌甲" {
		t.Fatal("清除未生效", v)
	}
	old := x.find(t, float64(2), x.source["baselineOn"].(string))["node"].(object)
	if old["leaderId"] != float64(1) {
		t.Fatal("覆盖历史")
	}
}

// TestOrgUXOwnerAudit 模拟审计中断后检查原表、历史和命令能否同号重试。
func TestOrgUXOwnerAudit(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "name", "品牌新名")
	x.call(t, uxPreview, q, 200)
	var once atomic.Bool
	x.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if code, _ := m.Field("event_code"); code == "ORG_POLICY_APPLIED" && !once.Swap(true) {
				return nil, errors.New("模拟审计失败")
			}
			return next.Mutate(ctx, m)
		})
	})
	x.call(t, uxApply, q, 503)
	if x.find(t, float64(2), x.today)["node"].(object)["name"] != "品牌甲" {
		t.Fatal("失败未回滚")
	}
	x.call(t, uxPreview, q, 200)
	x.call(t, uxApply, q, 200)
}

// TestOrgUXOwnerRace 同一个版本的两份确认最多成功一次。
func TestOrgUXOwnerRace(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	start, result := make(chan struct{}), make(chan int, 2)
	for _, name := range []string{"品牌改甲", "品牌改乙"} {
		q := uxPatch(t, x, "name", name)
		x.call(t, uxPreview, q, 200)
		raw, err := json.Marshal(q)
		ensure(t, err)
		req := httptest.NewRequest("POST", "/admin/v1/"+uxApply, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+x.token)
		req.Header.Set("Content-Type", "application/json")
		go func() { <-start; out := httptest.NewRecorder(); x.http.ServeHTTP(out, req); result <- out.Code }()
	}
	close(start)
	a, b := <-result, <-result
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatal(a, b)
	}
}

// TestOrgUXOwnerRestart 进程重建后按原号重查，不依赖保留的预览缓存。
func TestOrgUXOwnerRestart(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "name", "东区新名")
	x.call(t, uxPreview, q, 200)
	old := x.call(t, uxApply, q, 200)["id"]
	uxRebuild(x.fixture)
	x.call(t, treeRoute, nil, 401)
	x.token = x.call(t, "login", x.login, 200)["access_token"].(string)
	if x.call(t, uxApply, q, 200)["id"] != old || x.find(t, old, x.today)["node"].(object)["name"] != "东区新名" {
		t.Fatal("重启丢失原申请")
	}
}

// TestOrgUXOwnerBlocked 目标受保护或主管流程在用时不直存。
func TestOrgUXOwnerBlocked(t *testing.T) {
	x := workScenario(t)
	uxCertified(x)
	x.source["facts"].(object)["references"] = []object{{"tenantId": 1, "orgId": 2}}
	x.publish(t, x.create("测试门店", "A01"))
	if x.call(t, uxPreview, uxPatch(t, x, "name", "未放行"), 200)["route"] != "APPROVAL" {
		t.Fatal("保护引用被跳过")
	}
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	x.call(t, workflowRoot+"save-rule", workRuleRequest(t, x, object{"mode": "MANAGER"}), 200)
	q := uxPatch(t, x, "leaderId", 1)
	if x.call(t, uxPreview, q, 200)["route"] != "APPROVAL" {
		t.Fatal("主管规则被跳过")
	}
	x.call(t, uxApply, q, 409)
}

// uxRebuild 重建同数据库的整合账套服务、身份会话和预览缓存。
func uxRebuild(f *fixture) {
	db := f.db.Client
	auth := identity.New(db, f.key)
	rs := roles.New(db)
	m := service.Management{Directory: directory.NewWithMode(db, auth, directory.BooksMode), Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	f.http = server.NewHTTP(service.NewPlatform(auth, rs, accounts.New(rs, auth), m))
}

// TestOrgUXOwnerBadPolicy 配置数据单独失效，不取代或阻断原审批。
func TestOrgUXOwnerBadPolicy(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.source["policies"].([]object)[0]["bookId"] = "非账套"
	x.publish(t, x.create("测试门店", "A01"))
	if x.call(t, uxPreview, uxPatch(t, x, "name", "安全回退"), 200)["route"] != "APPROVAL" {
		t.Fatal("异常配置错误放行")
	}
	x.open(t)
}

// TestOrgUXOwnerOverlap 政策主体相同但其中一项缺证，不能仅挑选可放行的一条。
func TestOrgUXOwnerOverlap(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	other := uxPolicy(x, "UPDATE", "name")
	other["evidence"] = ""
	x.source["policies"] = append(x.source["policies"].([]object), other)
	x.publish(t, x.create("测试门店", "A01"))
	if x.call(t, uxPreview, uxPatch(t, x, "name", "重叠核准"), 200)["route"] != "APPROVAL" {
		t.Fatal("政策重叠")
	}
}
