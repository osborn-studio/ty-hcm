// 0067 用真实人事路由、查阅流水、命令与事件互证每次办理。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0067Approval 完成入职送审、原件交付与展示、拒绝未看即批和终审。
func TestPER0067Approval(t *testing.T) {
	o := realOriginals21(t)
	p := observe67(t, o.fixture)
	p.watch(o.reader, o.checker)
	out := o.submit(t)
	p.photo(o.body)
	// 核看前后用同一份批准条件，不能拿预览或交付替代展示。
	q := approvalAction(out, "APPROVE")
	o.checker.call(t, approvalPath+"preview", q, 400)
	o.view(t, o.checker, out)
	approvalConfirm(t, o.checker, q)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if o.db.Client.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatal("未产生唯一执行记录")
	}
	p.verify(3, "SUBMIT", "APPROVE")
}

// probe67 仅在单个非并行用例持有临时标记和未落盘的受控输出。
type probe67 struct {
	t       *testing.T          // 失败只报出口、类别、数量。
	f       *fixture            // 当前隔离模式。
	logs    bytes.Buffer        // 进程内标准日志和受控出口。
	replies bytes.Buffer        // 失败响应及头。
	markers map[string]string   // 来源各自不同。
	calls   map[string]string   // 首次成功受理的请求号到入口跟踪号。
	seen    map[string]struct{} // 防止不同 HTTP 请求共享跟踪号。
}

// observe67 复用现有采集器，测试退出时恢复原设置。
func observe67(t *testing.T, f *fixture) *probe67 {
	p := &probe67{t: t, f: f, markers: map[string]string{}, calls: map[string]string{}, seen: map[string]struct{}{}}
	old := log.Writer()
	log.SetOutput(&p.logs)
	t.Cleanup(func() { log.SetOutput(old) })
	return p
}

// watch 在真实路由边界旁路收集，不向请求注入跟踪号。
func (p *probe67) watch(actors ...*fixture) {
	for _, actor := range actors {
		next := actor.http
		p.markers["登录凭据"+strconv.Itoa(len(p.markers))] = actor.token
		actor.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			ensure(p.t, err)
			r.Body = io.NopCloser(bytes.NewReader(body))
			// 保留原处理器与响应状态，结束后严格核对本次产生的物理日志行。
			start := p.logs.Len()
			next.ServeHTTP(w, r)
			p.checkHTTP(w.(*httptest.ResponseRecorder), body, p.logs.String()[start:])
		})
	}
}

// checkHTTP 错误体必须带同号，重复受理仍保留首次成功命令的关联。
func (p *probe67) checkHTTP(out *httptest.ResponseRecorder, body []byte, logs string) {
	entries := per0002Entries(p.t, logs, out.Code)
	id := per0002Sequence(p.t, entries, out.Code)
	per0002Unique(p.t, p.seen, id)
	if out.Code >= 400 {
		p.replies.WriteString(out.Body.String())
		ensure(p.t, out.Header().Write(&p.replies))
		if trace, ok := per0002BodyTrace(out.Body.String()); !ok || trace != id || entries[len(entries)-1]["level"] != "error" {
			p.t.Error("错误返回与日志不一致")
		}
		return
	}
	// 同号重放仍有独立请求日志，数据库保留首次受理。
	if entries[0]["action"] == "ChangePersonnelApproval" {
		p.remember(body, id)
	}
}

// remember 不把用户请求号写入日志，只在内存中比对。
func (p *probe67) remember(body []byte, id string) {
	var q struct {
		Action    string // 办理动作。
		RequestID string `json:"requestId"` // 受理键。
	}
	ensure(p.t, json.Unmarshal(body, &q))
	if p.calls[q.Action] == "" {
		p.calls[q.Action] = q.RequestID + ":" + id
	}
}

// verify 逐类扫描后核对查阅、业务命令和事件的跟踪号，空样本不得通过。
func (p *probe67) verify(views int, actions ...string) {
	p.scan("运行日志", p.logs.String())
	p.scan("错误响应", p.replies.String())
	p.database()
	traces := p.traces()
	ctx := viewer.NewSystemViewerContext(p.t.Context())
	rows := p.f.db.Client.HcmPerViewLog.Query().AllX(ctx)
	if len(rows) != views {
		p.t.Errorf("查阅数 %d，预期 %d", len(rows), views)
	}
	for _, row := range rows {
		if !traces[row.TraceKey] {
			p.t.Error("查阅记录未关联完整跟踪")
		}
	}
	// 不能把单独登记的审批事件当作运行日志。
	if len(actions) > 0 {
		p.join(actions)
	}
	p.t.Logf("已核日志链 %d，HTTP %d，查阅 %d，办理 %d", len(traces), len(p.seen), len(rows), len(actions))
}

// traces 同时处理独立的服务查阅、识别和名册导出后台日志。
func (p *probe67) traces() map[string]bool {
	traces := map[string]bool{}
	actions := map[string]any{}
	for _, row := range per0002Entries(p.t, p.logs.String(), 0) {
		id := row["traceId"].(string)
		// 同一受控动作允许在依赖调用前追加 START。
		if actions[id] == nil {
			if row["result"] != "START" || row["level"] != "info" {
				p.t.Error("缺入口首行")
			}
			actions[id] = row["action"]
		}
		if actions[id] != row["action"] {
			p.t.Error("同一跟踪号跨动作")
		}
		traces[id] = row["result"] != "START"
	}
	p.requireDone(traces)
	return traces
}

// requireDone 缺末行与无日志都不允许通过。
func (p *probe67) requireDone(traces map[string]bool) {
	for _, done := range traces {
		if !done {
			p.t.Error("存在未结束的办理")
		}
	}
}

// join 先用合成请求号找原命令，再独立核实单凭运行跟踪号能否命中原事件。
func (p *probe67) join(actions []string) {
	commands := p.f.db.Client.HcmCommand.Query().AllX(viewer.NewSystemViewerContext(p.t.Context()))
	events := p.eventIDs()
	// 分别检查每次请求与其唯一的同号事件。
	for _, action := range actions {
		key, trace, ok := strings.Cut(p.calls[action], ":")
		found := 0
		for _, c := range commands {
			if c.RequestKey != key {
				continue
			}
			// 不能把数据库自行生成的另一条号误作链路打通。
			if !ok || trace != c.TraceID {
				p.t.Errorf("%s 入口跟踪号与命令断开", action)
			}
			if ids := events[c.ID]; len(ids) == 1 && ids[0] == c.TraceID {
				found++
			}
		}
		if !ok || found != 1 {
			p.t.Errorf("%s 命令关联事件数 %d", action, found)
		}
	}
}

// eventIDs 只加载一次命令和事件的关联，不在循环里逐笔查库。
func (p *probe67) eventIDs() map[int64][]string {
	db, ctx := p.f.db.Client, viewer.NewSystemViewerContext(p.t.Context())
	events := map[int64][]string{}
	for _, e := range db.HcmEvent.Query().AllX(ctx) {
		if e.CommandID != nil {
			events[*e.CommandID] = append(events[*e.CommandID], e.TraceID)
		}
	}
	return events
}

// TestPER0067Takeover 经办失权后指派，模拟审计故障回滚、恢复与重放。
func TestPER0067Takeover(t *testing.T) {
	a := unsealedTakeover0016(t, takeoverItems)
	a.revokeEntry0016(t)
	p := observe67(t, a.fixture)
	p.vault(a.officer)
	p.watch(a.officer, a.checker)
	a.in["reason"] = p.markers["处置说明"]
	a.checker.call(t, approvalPath+"preview", a.in, 403)
	q := pendingAction(t, a.officer, a.in)
	a.rollback(t, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.checkTakeover(t)
	p.verify(0, "TAKEOVER")
}

// TestPER0067Close 真锁期受阻后由独立处置人终止，同键重放不重复放占。
func TestPER0067Close(t *testing.T) {
	a := move0017Vault(t, false)
	p := observe67(t, a.fixture)
	p.vault(a.officer)
	p.watch(a.officer)
	a.officer.call(t, approvalPath+"preview", endRequest(a.ready), 409)
	a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	a.blocked(t, blocked)
	// 处置说明由本次实际密封器处理。
	q := endRequest(blocked)
	q["reason"] = p.markers["处置说明"]
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.closed(t)
	p.verify(0, "BLOCK", "TERMINATE")
}

// vault 登记本次实际使用的两种内存密钥，测试不读取任何部署密钥。
func (p *probe67) vault(f *fixture) {
	k := vaultRows19()[0].EnvelopeKeys
	v, err := per.NewEnvelope(k)
	ensure(p.t, err)
	p.markers["密封密钥"] = string(k.SealKey[:])
	p.markers["匹配密钥"] = string(k.MatchKey[:])
	p.markers["处置说明"] = "合成处置" + rand.Text()
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(perstore.WithPersonnelVault(r.Context(), v)))
	})
}

// TestPER0067Recognition 在实际资料仓储领取、取图、录入合成读数并复核差异。
func TestPER0067Recognition(t *testing.T) {
	v := setupVerification22(t)
	p := observe67(t, v.fixture)
	p.photo(v.body)
	p.markers["读数"], p.markers["核验说明"] = rand.Text(), rand.Text()
	j := v.job(t, per.IDName)
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	p.recognize(v, repo, j)
	// 机器取图独立记账，再以当前核验人的展示凭据人工退回。
	p.verify(1)
	p.watch(v.reader)
	itemCall36{t: t, o: v.originals21, item: "name", generation: j.Generation,
		asset: j.Asset, edition: j.Edition, note: p.markers["核验说明"]}.call()
	row := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
	if row.State != "RETURNED" || row.Generation != j.Generation || row.ReasonRef == nil || *row.ReasonRef <= 0 {
		t.Fatal("人工退回未保留本代核验和说明")
	}
	p.verify(4)
}

// recognize 只在内存中比对原件，退出即清除。
func (p *probe67) recognize(v *verification22, repo data.RecognitionRepo, j per.PhotoRequest) {
	t := p.t
	l, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	raw, err := repo.Photo(v.ctx, l)
	ensure(t, err)
	defer clear(raw)
	if !bytes.Equal(raw, v.body) {
		t.Fatal("未取到指定合成件")
	}
	// 不接外部识别服务，实测写回与人工核验。
	h, err := repo.Finish(v.ctx, l, per.Observation{Text: p.markers["读数"]})
	ensure(t, err)
	if h.Result != per.Different {
		t.Fatal("应识别为差异")
	}
}
