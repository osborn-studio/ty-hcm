//go:build uxacceptance

// 造数时的授权、模板和撤销都走真实接口，不直接写授权表。
package localdb

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"

	"go-wind-admin/app/admin/service/internal/server"
)

// caller 一个已登录并选好账套的身份。
type caller struct {
	t     *testing.T   // 本次用例
	h     http.Handler // 进程内服务
	token string       // 只在内存中保留
}

// signIn 按页面相同的加密方式登录，再选定账套。
func (x *otherRun) signIn(name, book string) *caller {
	key := []byte(os.Getenv("VITE_AES_KEY"))
	data, err := crypto.AesEncrypt([]byte(os.Getenv("UX_SAMPLE_PASSWORD")), key, key)
	checkFixture(x.t, err)
	c := &caller{t: x.t, h: server.NewHTTP(x.svc)}
	in := kv{"username": name, "password": base64.StdEncoding.EncodeToString(data), "grant_type": "password"}
	c.token = c.call("login", in)["access_token"].(string)
	if fmt.Sprint(c.call("books", nil)["selectedId"]) != book {
		c.token = c.call("books/select", kv{"bookId": book})["access_token"].(string)
	}
	return c
}

// call 有正文用 POST，没有用 GET。非成功状态只报路径、状态码和错误原因。
func (c *caller) call(path string, in kv) kv {
	c.t.Helper()
	method, body := http.MethodGet, []byte(nil)
	if in != nil {
		raw, err := json.Marshal(in)
		checkFixture(c.t, err)
		method, body = http.MethodPost, raw
	}
	req := httptest.NewRequest(method, "/admin/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	out := kv{}
	err := json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || err != nil {
		c.t.Fatalf("%s 返回 %d %v %v", path, w.Code, out["reason"], out["message"])
	}
	return out
}

// direct 给一名成员办理单笔直接授权，起止日覆盖昨天到后天。
func (c *caller) direct(user int, item, object string) {
	now := time.Now().UTC()
	q := c.panel(user, "GRANT", "合成样本授权")
	q["itemId"], q["objectId"] = item, object
	q["until"] = now.Add(24 * time.Hour).Format(time.RFC3339)
	q["dateFrom"], q["dateTo"] = now.AddDate(0, 0, -1).Format(time.DateOnly), now.AddDate(0, 0, 2).Format(time.DateOnly)
	c.commit(q)
}

// revoke 撤销该成员指定事项的直接授权，原因原样保留。
func (c *caller) revoke(user int, item, reason string) {
	q := c.panel(user, "REVOKE", reason)
	rows, _ := c.call(fmt.Sprint("enterprise-access/panel?userId=", user), nil)["direct"].([]any)
	for _, raw := range rows {
		if row := raw.(kv); row["itemId"] == item {
			q["recordId"], q["recordVersion"] = row["id"], row["version"]
		}
	}
	c.commit(q)
}

// panel 取得当前授权版本，组成一次办理申请。
func (c *caller) panel(user int, action, reason string) kv {
	p := c.call(fmt.Sprint("enterprise-access/panel?userId=", user), nil)
	return kv{"action": action, "userId": user, "reason": reason, "revision": p["revision"], "guardVersion": p["guardVersion"], "requestKey": rand.Text()}
}

// commit 先预览再提交同一申请。
func (c *caller) commit(q kv) {
	c.call("enterprise-access/preview", q)
	c.call("enterprise-access/apply", q)
}

// template 给角色设定业务模板，有效期限于本次运行。
func (c *caller) template(role int, version string, items ...kv) {
	const path = "enterprise-roles/template"
	v := c.call(fmt.Sprintf("%s?roleId=%d", path, role), nil)
	for _, r := range items {
		r["bookId"], r["sourceVersion"] = "1", version
		r["until"] = time.Now().UTC().Add(8 * time.Hour).Format(time.RFC3339)
	}
	in := kv{"roleId": role, "expectedVersion": v["role"].(kv)["version"], "revision": v["revision"], "action": "EDIT",
		"reason": "合成样本核准上限", "requestKey": rand.Text(), "rules": items}
	in["guardVersion"] = c.call(path+"/preview", in)["guardVersion"]
	c.call(path+"/apply", in)
}
