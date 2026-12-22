// 通过真实 HTTP 路由核验账号开户、身份变更及会话失效。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/pkg/entgo/viewer"
)

// 接口只接受会话范围内的操作。
const (
	listPath    = "hcm/accounts"
	previewPath = listPath + "/preview"
	changePath  = listPath + "/change"
	peoplePath  = "hcm/account-people"
)

// accountFixture 登录已初始化的真实管理员。
func accountFixture(t *testing.T) *fixture {
	f := start(t)
	f.call(t, listPath, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	return f
}

// newAccountInput 每个测试动态生成独立凭据，禁止回显。
func newAccountInput(t *testing.T, f *fixture) object {
	data, err := crypto.AesEncrypt([]byte(rand.Text()), []byte(f.key), []byte(f.key))
	ensure(t, err)
	return object{"username": "new-member", "password": base64.StdEncoding.EncodeToString(data), "realname": "测试成员", "action": "CREATE", "reason": "新入职", "requestKey": rand.Text()}
}

// confirmInput 客户端只提交预览凭证和原始请求键。
func confirmInput(t *testing.T, f *fixture, input object) object {
	view := f.call(t, previewPath, input, 200)
	if view["action"] != input["action"] || view["ticket"] == "" || view["password"] != nil {
		t.Fatal("预览不完整或含口令")
	}
	result := object{"requestKey": input["requestKey"], "action": input["action"], "ticket": view["ticket"]}
	if input["id"] != nil {
		result["id"] = input["id"]
	}
	return result
}

// onboard 预览阶段无写入。已受理请求可幂等重试。
func onboard(t *testing.T, f *fixture) (object, object) {
	input := newAccountInput(t, f)
	c := confirmInput(t, f, input)
	if f.call(t, listPath+"?query=new-member", nil, 200)["total"] != "0" {
		t.Fatal("预览已经写入账号")
	}
	row := f.call(t, changePath, c, 200)
	if row["version"] != "1" || row["status"] != "NORMAL" || row["bound"] != false {
		t.Fatal("新账号初始状态错误")
	}
	f.restart()
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if f.call(t, changePath, c, 200)["id"] != row["id"] {
		t.Fatal("重启后重试结果不同")
	}
	c["ticket"] = rand.Text()
	f.call(t, changePath, c, 409)
	login := object{"username": input["username"], "password": input["password"], "grant_type": "password"}
	return row, login
}

// actionInput 版本来自上一次查询或受理回执。
func actionInput(row object, action string) object {
	return object{"id": row["id"], "expectedVersion": row["version"], "requestKey": rand.Text(), "reason": "测试变更", "action": action}
}

// detail 只根据服务端返回的账号标识回读。
func detail(t *testing.T, f *fixture, row object) object {
	return f.call(t, fmt.Sprintf("%s/%.0f", listPath, row["id"]), nil, 200)
}

// TestAccountDetailAssignmentsHTTP 在开始具体办理前即可区分已有分配与空账号。
func TestAccountDetailAssignmentsHTTP(t *testing.T) {
	f := accountFixture(t)
	admin := f.call(t, "me", nil, 200)
	if detail(t, f, admin)["assignments"] != "1" {
		t.Fatal("管理员详情缺少当前及预约的分配数")
	}
	// 普通账号未获得任何角色，显式的零不能被省略。
	row, _ := onboard(t, f)
	if detail(t, f, row)["assignments"] != "0" {
		t.Fatal("未分配账号未返回零计数")
	}
}

// TestAccountAccessHTTP 新增无业务权限账号，两个会话和续期均随停用失效。
func TestAccountAccessHTTP(t *testing.T) {
	f := accountFixture(t)
	row, login := onboard(t, f)
	assertNoRoles(t, f, row)
	session := memberSessions(t, f, login)
	disable := actionInput(row, "DISABLE")
	row = f.call(t, changePath, confirmInput(t, f, disable), 200)
	if detail(t, f, row)["status"] != "DISABLED" || row["version"] != "2" {
		t.Fatal("停用未生效")
	}
	f.call(t, previewPath, disable, 409)
	f.call(t, "login", login, 401)
	invalidSessions(t, f, session)
	row = f.call(t, changePath, confirmInput(t, f, actionInput(row, "ENABLE")), 200)
	invalidSessions(t, f, session)
	memberSessions(t, f, login)
	if row["version"] != "3" || row["status"] != "NORMAL" {
		t.Fatal("重新启用错误")
	}
	checkEvents(t, f, 3, login)
}

// memberSessions 真实登录两次并验证普通成员不得调用管理接口。
func memberSessions(t *testing.T, f *fixture, login object) []object {
	one := f.call(t, "login", login, 200)
	two := f.call(t, "login", login, 200)
	member := *f
	member.token = one["access_token"].(string)
	member.call(t, "me", nil, 200)
	member.call(t, listPath, nil, 403)
	member.call(t, peoplePath, nil, 403)
	member.call(t, previewPath, object{}, 403)
	member.call(t, changePath, object{}, 403)
	return []object{one, two}
}

// invalidSessions 同时复核旧的访问令牌及续期令牌。
func invalidSessions(t *testing.T, f *fixture, sessions []object) {
	member := *f
	for _, old := range sessions {
		member.token = old["access_token"].(string)
		member.call(t, "me", nil, 401)
		member.call(t, "refresh-token", object{"refresh_token": old["refresh_token"], "grant_type": "refresh_token"}, 401)
	}
}

// checkEvents 每次成功办理恰有一单一事件，受限载荷不含凭据。
func checkEvents(t *testing.T, f *fixture, n int, login object) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	events := f.db.Client.HcmEvent.Query().AllX(ctx)
	if len(events) != n || f.db.Client.HcmCommand.Query().CountX(ctx) != n {
		t.Fatal("重复受理或审计丢失")
	}
	for _, e := range events {
		text := string(e.Details)
		if strings.Contains(text, login["password"].(string)) || strings.Contains(text, "$2") || strings.Contains(text, "ticket") || e.BookID == nil {
			t.Fatal("审计含敏感字段或缺少账套")
		}
	}
}

// catalog 在临时目录为当前企业生成两个同名人员和一个外企人员。
func catalog(t *testing.T, f *fixture, suffix string) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	people := []object{}
	for n, key := range []string{"m1", "m2", "other"} {
		tenant := book.TenantID
		if n == 2 {
			tenant++
		}
		people = append(people, object{"tenantId": tenant, "bookId": fmt.Sprint(book.ID), "personKey": key, "name": "同名成员", "evidenceRef": key + suffix})
	}
	data, err := json.Marshal(people)
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "verified.json")
	ensure(t, os.WriteFile(file, data, 0600))
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", file)
}

// TestAccountBindingHTTP 新人员不会继承旧会话，旧关联保留且新关联唯一。
func TestAccountBindingHTTP(t *testing.T) {
	f := accountFixture(t)
	row, login := onboard(t, f)
	checkCandidates(t, f, row)
	for _, step := range []struct{ action, key string }{{"BIND", "m1"}, {"REBIND", "m2"}, {"UNBIND", ""}} {
		old := memberSessions(t, f, login)
		in := actionInput(row, step.action)
		in["personKey"] = step.key
		row = f.call(t, changePath, confirmInput(t, f, in), 200)
		invalidSessions(t, f, old)
		if detail(t, f, row)["personKey"] != step.key {
			t.Fatal("当前人员错误")
		}
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	records := f.db.Client.HcmPersonBinding.Query().AllX(ctx)
	if len(records) != 2 || records[0].EndedAt == nil || records[1].EndedAt == nil {
		t.Fatal("历史关联错误")
	}
	checkEvents(t, f, 4, login)
}

// checkCandidates 缺证据、跨企、核准记录在预览后改变时均拒绝。
func checkCandidates(t *testing.T, f *fixture, row object) {
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", "")
	in := actionInput(row, "BIND")
	in["personKey"] = "m1"
	f.call(t, previewPath, in, 400)
	catalog(t, f, "v1")
	ps := f.call(t, peoplePath, nil, 200)["items"].([]any)
	if len(ps) != 2 || ps[0].(object)["evidenceRef"] != nil {
		t.Fatal("目录越权或泄露核准引用")
	}
	c := confirmInput(t, f, in)
	catalog(t, f, "v2")
	f.call(t, changePath, c, 409)
	in["personKey"] = "other"
	f.call(t, previewPath, in, 400)
}

// assertNoRoles 开户不能自动继承业务或管理权。
func assertNoRoles(t *testing.T, f *fixture, row object) {
	if len(detail(t, f, row)["roles"].([]any)) != 0 {
		t.Fatal("开户自动获得角色")
	}
}
