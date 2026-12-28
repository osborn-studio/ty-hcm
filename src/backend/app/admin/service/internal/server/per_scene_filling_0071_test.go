// P60 从正式本人填写验证逾期不自动取消、切换保留材料及旧本人提交不能越过代录。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
)

// filling71 本人未提交的新单，始终使用真实的独立员工与 HR 登录。
type filling71 struct {
	x    *formal0037 // 发单环境
	v    *intake0035 // 当前材料
	self *fixture    // 员工登录
}

// TestPER0071LateFilling 已过约定日仍待填写，定时轮次跑过也不取消，切回本人保留已填值及全部原件。
func TestPER0071LateFilling(t *testing.T) {
	f := openFilling71(t)
	f.late(t)
	f.timer(t)
	// 逾期后记下本人已填的值和材料，作为回切后比对的基线。
	before := f.v.selfRead0037(t, f.self)
	form := f.content(t)
	f.proxy(t)
	// 以显式 proxy=false 切回本人填写，不能依赖默认省略。
	q := object{"target": f.v.finalTarget0036(), "requestId": rand.Text(), "proxy": false}
	raw, err := json.Marshal(q)
	ensure(t, err)
	code := (fillingPost71{f.v.reader, verifyPath + "proxy/switch", raw}).post()
	f.v.refresh0037(t)
	t.Logf("回切结果：状态码%d，实际模式%s", code, f.v.d.FillMode)
	require.Equal(t, 200, code)
	// 回切后仍待填写，已填值、原件和银行卡都保留。
	after := f.v.selfRead0037(t, f.self)
	require.Equal(t, "SELF", f.v.d.FillMode)
	require.Equal(t, "FILL", after["stage"])
	require.Equal(t, before["values"], after["values"])
	require.Equal(t, form.Originals, f.content(t).Originals)
	require.Equal(t, form.Card, f.content(t).Card)
}

// TestPER0071FillingSubmitRace 代录已接管时，员工旧页与 HR 同时提交只能一次送核且材料不丢。
func TestPER0071FillingSubmitRace(t *testing.T) {
	f := openFilling71(t)
	f.late(t)
	// 员工旧页带着本人声明，与 HR 代录页同时提交。
	old := f.v.selfChangeBody0035(t, nil, rand.Text())
	old["truth"] = true
	form := f.content(t)
	f.proxy(t)
	hr := object{"target": f.v.finalTarget0036(), "requestId": rand.Text(), "submit": true}
	f.race(t, old, hr)
	f.v.refresh0037(t)
	// 只有 HR 送核成功，填写方式仍是代录，材料未丢，也没有留下本人声明。
	require.Equal(t, "VERIFY", f.v.d.Stage)
	require.Equal(t, "PROXY", f.v.d.FillMode)
	require.Zero(t, f.v.selfEvidenceCount(t, "ENTRY_TRUTH"))
	require.Equal(t, form.Originals, f.content(t).Originals)
	require.Equal(t, form.Card, f.content(t).Card)
	page := f.v.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(f.v.d.CaseID), "purpose": "PROXY"}, 200)
	require.Equal(t, f.x.person.Name, page["values"].(object)["name"])
	require.Equal(t, f.x.person.Phone, page["values"].(object)["phone"])
}

// openFilling71 经正式发单、本人登录和密封上传准备未送核稿，不手改状态。
func openFilling71(t *testing.T) filling71 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: proxyCatalog0036})
	v, self := x.selfOpen0035(t, x.register0037(t))
	v.selfSave0037(t, self, x.person.details0037())
	v.selfPhoto0037(t, self, "ID_BOTH")
	v.selfPhoto0037(t, self, "BANK_CARD")
	v.refresh0037(t)
	return filling71{x: x, v: v, self: self}
}

// late 只推进本用例的账套锁内时钟，实际单据和到岗日期都不写回。
func (f filling71) late(t *testing.T) {
	t.Helper()
	day, err := time.Parse(time.DateOnly, f.x.day)
	ensure(t, err)
	f.x.choose0037(t, day.AddDate(0, 0, 1).Format(time.DateOnly))
	// 推到次日零点，独立24小时管理授权仍有效，避免误把失权当业务逾期。
	f.x.offset.Add(-int64(12 * time.Hour))
	view := f.v.selfRead0037(t, f.self)
	require.Equal(t, "FILL", view["stage"])
	require.Contains(t, view["actions"], "SUBMIT")
	f.v.refresh0037(t)
	require.Equal(t, "DRAFT", f.x.db.Client.HcmRevision.GetX(f.x.ctx, f.v.d.RevisionID).ApprovalState)
}

// timer 在约定日 60 天后跑正式定时到期入口：未取消的待填写单没有到期任务，轮次不处理，不停号也不取消。
func (f filling71) timer(t *testing.T) {
	t.Helper()
	ctx, db := f.x.ctx, f.x.db.Client
	day, err := time.Parse(time.DateOnly, f.x.day)
	ensure(t, err)
	done, err := data.RunDueEntryExpiry(ctx, db, day.AddDate(0, 0, 60))
	ensure(t, err)
	require.Zero(t, done)
	require.False(t, db.HcmPerDelivery.Query().Where(d.Kind("ENTRY_EXPIRY")).ExistX(ctx))
	f.v.refresh0037(t)
	require.Equal(t, "FILL", f.v.d.Stage)
	require.Contains(t, f.v.selfRead0037(t, f.self)["actions"], "SUBMIT")
}

// proxy 正式切换只能改变填写职责，之前员工上传的材料仍属于同一新单。
func (f filling71) proxy(t *testing.T) {
	t.Helper()
	f.v.store.Session = proxyActor0036(t, f.v.reader)
	f.v.finalSwitch0036(t, f.x, object{"kind": "NO_COMPUTER"})
}

// content 只在测试断言读取受控引用，不解封或打印密文和照片。
func (f filling71) content(t *testing.T) data.FormContent {
	t.Helper()
	var form data.FormContent
	ensure(t, json.Unmarshal(f.x.db.Client.HcmPerDocket.GetX(f.x.ctx, f.v.d.ID).Form, &form))
	return form
}

// fillingPost71 并发请求只带已经序列化的请求与各自真实令牌。
type fillingPost71 struct {
	actor *fixture // 当前登录
	path  string   // 正式入口
	body  []byte   // 合成资料请求
}

// race 员工旧页与 HR 新页同时送达，不在 goroutine 内调用测试终止函数。
func (f filling71) race(t *testing.T, old, hr object) {
	t.Helper()
	selfBody, err := json.Marshal(old)
	ensure(t, err)
	hrBody, err := json.Marshal(hr)
	ensure(t, err)
	result := make(chan int, 2)
	for _, q := range []fillingPost71{{f.self, "my-entry/declare", selfBody}, {f.v.reader, verifyPath + "proxy/save", hrBody}} {
		go func(q fillingPost71) { result <- q.post() }(q)
	}
	got := []int{<-result, <-result}
	sort.Ints(got)
	require.Equal(t, []int{200, 409}, got)
}

// post 两条请求均进入同一个真实 HTTP 服务，不直调业务方法。
func (q fillingPost71) post() int {
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+q.path, bytes.NewReader(q.body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+q.actor.token)
	out := httptest.NewRecorder()
	q.actor.http.ServeHTTP(out, req)
	return out.Code
}
