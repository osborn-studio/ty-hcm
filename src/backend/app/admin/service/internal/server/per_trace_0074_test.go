// 从真实 HTTP 入口反查业务记录。只在测试进程内核对随机号，不打印请求和响应。
package server_test

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// trace74 观察本次真实办理日志，保留上一笔同键重试的入口号。
type trace74 struct {
	f  *fixture // 该会话使用的隔离库。
	id string   // 最近一次观察到的入口跟踪号。
}

// watch74 在指定路由旁路核对现有 0002 白名单，并投递格式正确的伪造跟踪头。
func watch74(t *testing.T, f *fixture, route string) *trace74 {
	t.Helper()
	p, next := &trace74{f: f}, f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/admin/v1/"+approvalPath+route {
			next.ServeHTTP(w, r)
			return
		}
		// 只截获单次同步请求，真实中间件和响应写入路径保持不变。
		var logs bytes.Buffer
		old := log.Writer()
		log.SetOutput(&logs)
		defer log.SetOutput(old)
		r.Header.Set("X-Trace-Id", strings.Repeat("a", 40))
		next.ServeHTTP(w, r)
		p.observe(t, w.(*httptest.ResponseRecorder), logs.String())
	})
	t.Cleanup(func() { f.http = next })
	return p
}

// observe 同一次请求从入口到 HTTP 状态保持同号，重试使用新的服务器随机号。
func (p *trace74) observe(t *testing.T, out *httptest.ResponseRecorder, logs string) {
	t.Helper()
	id := per0002Sequence(t, per0002Entries(t, logs, out.Code), out.Code)
	if id == strings.Repeat("a", 40) || id == p.id {
		t.Fatal("采用了客户端或上次请求的跟踪号")
	}
	p.id = id
	// 错误体须携带同一跟踪号，既包括先留证再冲突，也包括未获办理权限。
	if out.Code < http.StatusBadRequest {
		return
	}
	trace, ok := per0002BodyTrace(out.Body.String())
	if !ok || trace != id {
		t.Fatal("错误响应未返回本次入口跟踪号")
	}
	if out.Code == http.StatusForbidden {
		ctx := viewer.NewSystemViewerContext(t.Context())
		if p.f.db.Client.HcmEvent.Query().Where(hcmevent.EventCode("WF_DENIED"), hcmevent.TraceID(trace)).CountX(ctx) != 1 {
			t.Error("拒绝响应、入口与拒绝事件的跟踪号不一致")
		}
	}
}

// confirm 在同一会话顺序办理多个动作时，每次立即回查对应的命令和事件。
func (p *trace74) confirm(t *testing.T, q object) object {
	t.Helper()
	out := approvalConfirm(t, p.f, q)
	p.saved(t, q["action"].(string))
	return out
}

// command74 只保留原命令和事件的标识，避免回执变化掩盖重写。
type command74 struct {
	command, event int64  // 首办时产生的唯一记录。
	trace          string // 首次受理的入口号。
}

// saved 分别按办理动作和命令外键锁定唯一记录，核实两者都可按入口号找回。
func (p *trace74) saved(t *testing.T, action string) command74 {
	t.Helper()
	db, ctx := p.f.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_" + action)).OnlyX(ctx)
	e := db.HcmEvent.Query().Where(hcmevent.CommandID(c.ID)).OnlyX(ctx)
	if p.id == "" || c.TraceID != p.id || e.TraceID != p.id {
		t.Errorf("%s 的入口、命令和事件跟踪号不一致", action)
	}
	return command74{c.ID, e.ID, p.id}
}

// TestPER0016Trace 无权、接手和同键重试各自留下独立入口，原业务记录不重复也不换号。
func TestPER0016Trace(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	denied := watch74(t, a.checker, "preview")
	a.checker.call(t, approvalPath+"preview", a.in, 403)
	p := watch74(t, a.officer, "change")
	first := approvalConfirm(t, a.officer, a.in)
	initial := *p
	original := initial.saved(t, "TAKEOVER")
	retry := a.officer.call(t, approvalPath+"change", a.in, 200)
	if denied.id == "" || denied.id == original.trace || p.id == original.trace || retry["revisionId"] != first["revisionId"] || retry["version"] != first["version"] {
		t.Fatal("重试未返回原受理结果或请求间复用了跟踪号")
	}
	// 再按原号核对同一命令与同一事件，防止重试改写。
	if initial.saved(t, "TAKEOVER") != original {
		t.Fatal("重试修改了原受理记录")
	}
}
