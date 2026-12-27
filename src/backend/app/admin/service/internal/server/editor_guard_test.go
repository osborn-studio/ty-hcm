// 新旧入口的同人限制、身份收回和预约并发均在独立企业内核验。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestEditorSamePerson 账号未绑人但已在管理登记中核准本人，其他同人账号也不得增权。
func TestEditorSamePerson(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	r := enterpriseMemberRole(t, f)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	// 用户页和角色页都不能给自己的另一个账号授予目录角色。
	member := memberEntry(t, f, "users", id)
	f.putDirectory(t, fmt.Sprint("users/", id), dirUpdate(member, "roleIds", []any{r}), 403)
	in := editExisting(t, f, id)
	in["allocations"] = []object{editorAllocation(r, "a")}
	f.call(t, editorPath+"/preview", in, 403)
	delete(in, "allocations")
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 403)
}

// TestEditorDisable 停用后原会话失效。启用后不再自动恢复任何业务范围。
func TestEditorDisable(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	role := enterpriseMemberRole(t, f)
	in := editExisting(t, f, id)
	in["allocations"] = []object{editorAllocation(role, "a")}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	other := *f
	// 停用前先取得独立会话，验证原登录也会随停用失效。
	other.token = other.call(t, "login", login, 200)["access_token"].(string)
	editorAction(t, f, id, "DISABLE")
	other.call(t, "me", nil, 401)
	editorAction(t, f, id, "ENABLE")
	other.call(t, "me", nil, 401)
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if sizeOf(v["assignments"]) != 0 || v["account"].(object)["personKey"] != "m1" {
		t.Fatal("误恢复职责或破坏人员关系")
	}
	editorAction(t, f, id, "UNBIND")
}

// editorAction 对目标身份执行一次全新的预览和确认，分别返回影响与回执。
func editorAction(t *testing.T, f *fixture, id any, action string) (object, object) {
	t.Helper()
	in := editExisting(t, f, id)
	in["identityAction"] = action
	preview := f.call(t, editorPath+"/preview", in, 200)
	return preview, f.call(t, editorPath+"/apply", in, 200)
}

// TestEditorLastManager 管理人仅剩一位时不允许停用账号。
func TestEditorLastManager(t *testing.T) {
	f := templateFixture(t)
	in := editExisting(t, f, f.call(t, "me", nil, 200)["id"])
	in["identityAction"] = "DISABLE"
	f.call(t, editorPath+"/preview", in, 409)
	f.call(t, editorPath, nil, 200)
}

// TestEditorConcurrentRemoval 双方预览均合法。提交后只能一人留任。
func TestEditorConcurrentRemoval(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	other := *f
	other.token = other.call(t, "login", login, 200)["access_token"].(string)
	// 两份请求共用起跑信号，避免第二次预览已获知第一次提交结果。
	start := make(chan struct{})
	a := removal(t, f, id, start)
	b := removal(t, &other, f.call(t, "me", nil, 200)["id"], start)
	close(start)
	p, q := <-a, <-b
	if q == 200 {
		p, q = q, p
	}
	if p != 200 || (q != 403 && q != 409) {
		t.Fatalf("互撤结果异常 %d 和 %d", p, q)
	}
}

// removal 双方以相同企业版本和各自登录上下文同时提交。
func removal(t *testing.T, f *fixture, id any, start <-chan struct{}) <-chan int {
	t.Helper()
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "REMOVE"}
	f.call(t, editorPath+"/preview", in, 200)
	data, err := json.Marshal(in)
	ensure(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+editorPath+"/apply", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	// 请求必须携带各自的真实会话，不能共享同一管理员令牌。
	req.Header.Set("Authorization", "Bearer "+f.token)
	result := make(chan int, 1)
	go func() {
		out := httptest.NewRecorder()
		<-start
		f.http.ServeHTTP(out, req)
		result <- out.Code
	}()
	return result
}
