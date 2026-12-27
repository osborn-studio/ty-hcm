package server_test

import (
	"bytes"
	"encoding/json"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestDirectDisable 即使重新启用同一人员，停用时已失效的直授也不能复活。
func TestDirectDisable(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	other := directLogin(t, f, login)
	profileCount(t, other, 1)
	editorAction(t, f, id, "DISABLE")
	other.call(t, accessRoot+"mine", nil, 401)
	editorAction(t, f, id, "ENABLE")
	directSim(t, f, object{"userId": id, "caseId": "view1"}, false)
	record := f.db.Client.HcmDirectGrant.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if record.RevokedAt == nil || record.Version != 2 {
		t.Fatal("停用时未终止授权")
	}
	// 同一账号重新启用不能留下仍在生效的旧来源。
	basis := f.db.Client.HcmPerGrantBasis.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if basis.EndAt == nil || !record.RevokedAt.Equal(*basis.EndAt) {
		t.Fatal("停用时没有同步结束直授来源")
	}
}

// TestDirectAlias 同人账号不得自授，也不能给自己解除他人施加的限制。
func TestDirectAlias(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	r := directCommit(t, f, directRequest(t, f, id, "DENY"))
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	f.call(t, accessRoot+"preview", directRequest(t, f, id, "GRANT"), 403)
	q := directRequest(t, f, id, "REVOKE")
	q["recordId"], q["recordVersion"] = r["id"], r["version"]
	f.call(t, accessRoot+"preview", q, 403)
}

// secondManager 独立账号获得管理资格后仍需单独登记可转授业务范围。
func secondManager(t *testing.T, f *fixture) *fixture {
	t.Helper()
	id, login := bindEditor(t, f)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.source["managers"] = append(c.source["managers"].([]object), object{"userId": id, "personKey": "m1"})
	c.publish(t)
	return directLogin(t, f, login)
}

// TestDirectRace 两个独立管理员同一版本提交，只有一个能取得回执，另一方必须重读。
func TestDirectRace(t *testing.T) {
	f := templateFixture(t)
	admin := secondManager(t, f)
	in := editorInput(t, f)
	in["personKey"] = "m2"
	in["directory"].(object)["data"].(object)["username"] = "direct_worker"
	f.call(t, editorPath+"/preview", in, 200)
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	// 同核准版本的两笔请求共用起跑信号。
	start := make(chan struct{})
	one := submitGrant(t, f, id, start)
	two := submitGrant(t, admin, id, start)
	close(start)
	x, y := <-one, <-two
	if min(x, y) != 200 || max(x, y) != 409 {
		t.Fatalf("并发办理异常 %d %d", x, y)
	}
	if f.db.Client.HcmDirectGrant.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("重复生效")
	}
}

// submitGrant 并发前让两个合法管理员均完成预演。
func submitGrant(t *testing.T, f *fixture, id any, start <-chan struct{}) <-chan int {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	f.call(t, accessRoot+"preview", q, 200)
	data, err := json.Marshal(q)
	ensure(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+accessRoot+"apply", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	// 每个响应独立记录，主测试统一核对。
	result := make(chan int, 1)
	go func() {
		out := httptest.NewRecorder()
		<-start
		f.http.ServeHTTP(out, req)
		result <- out.Code
	}()
	return result
}
