// 受控处理方仅注入测试请求上下文，不能由请求体或请求头指定。
package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	// 原事务和实际指令。
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	// 处理方以原修订为锚。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// executionProbe 独立记录已提交的尝试和原号查询。
type executionProbe struct {
	sync.Mutex
	facts   directory.EntryFacts  // 受控核验结果
	calls   []directory.EntryCall // 已实际联系的处理方
	outcome string                // 模拟结果
}

// entryProbe 到岗事实与执行服务均已核准。
func entryProbe() *executionProbe {
	return &executionProbe{facts: directory.EntryFacts{Service: true, Arrived: true, Evidence: "attendance-proof"}}
}

// Inspect 不登记投递，预览只复核受控资料。
func (p *executionProbe) Inspect(context.Context, *ent.Tx, directory.EntryCall) (directory.EntryFacts, error) {
	return p.facts, nil
}

// Handle 记录实际提交事务后联系的原指令。超时不应再次投递。
func (p *executionProbe) Handle(_ context.Context, _ *ent.Tx, c directory.EntryCall) (flow.Receipt, error) {
	p.Lock()
	defer p.Unlock()
	p.calls = append(p.calls, c)
	r := flow.Receipt{Identity: c.Identity, AttemptNo: c.Attempt, Outcome: p.outcome}
	// 处理方只返回与实际尝试对应的证据。
	switch p.outcome {
	case "":
		return r, errors.New("模拟回执丢失")
	case "APPLIED":
		r.ReceiptKey, r.ResultRef = "registered", "fact-version"
	case "TERMINATED", "NOT_APPLIED":
		r.EvidenceRef, r.Sealed = "sealed", true
	}
	return r, nil
}

// restart 新服务仍然从同一数据库回读，不复制内存中的审批记录。
func (p *executionProbe) restart(t *testing.T, f *fixture) {
	t.Helper()
	restartPersonnel(t, f)
	p.install(f)
}

// restartPersonnel 重建服务，复用原始配置并重新登录。
func restartPersonnel(t *testing.T, f *fixture) {
	t.Helper()
	restartRecognition56(t, f, service.LocalRecognition{})
}

// restartRecognition56 在同一隔离库重建服务，专门验证停机后的识别入口。
func restartRecognition56(t *testing.T, f *fixture, cfg service.LocalRecognition) {
	t.Helper()
	db := f.db.Client
	auth, r := identity.New(db, f.key), roles.New(db)
	m := service.Management{Recognition: cfg, Directory: directory.NewWithMode(db, auth, directory.BooksMode), Allocations: allocation.New(db, r), Authority: adminchange.New(r)}
	platform := service.NewPlatform(auth, r, accounts.New(r, auth), m)
	platform.Database = db
	// 旧平台提供原材料仓储，重启后的请求和观察均使用新平台。
	f.http = restartedHTTP(platform, f)
	f.platform = platform
	f.token = perLoginHTTP(t, f, f.login).token
}

// restartedHTTP 已登记库外密钥时沿用正式材料装配，其他旧夹具保留原仓储。
func restartedHTTP(platform *service.Platform, f *fixture) http.Handler {
	if os.Getenv("PLAT_PER_KEYS_FILE") != "" {
		return server.NewPersonnelHTTP(platform, f.db.Client, data.InstalledPersonnelKeys())
	}
	// 无密钥旧用例不得借重启获得新材料权限。
	platform.Materials = f.platform.Materials
	return server.NewHTTP(platform)
}

// install 在保留原身份服务时仅增加受控处理方。
func (p *executionProbe) install(f *fixture) {
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := directory.WithEntryProcessor(r.Context(), p)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TestPERExecutionRestart 丢失回执只允许原号回查，原请求重放不能二次投递。
func TestPERExecutionRestart(t *testing.T) {
	a := approvalSetup(t)
	out := executionReady(t, a)
	p := entryProbe()
	p.install(a.reader)
	q := entryAction(out, "DISPATCH")
	result := approvalConfirm(t, a.reader, q)
	if result["execution"] != "CHECKING" || len(p.calls) != 1 || p.calls[0].Mode != "DISPATCH" {
		t.Fatal("首次投递未持久化待核", result["execution"], result["issue"])
	}
	// 新实例仅使用持久化的原号和尝试号。
	p.restart(t, a.reader)
	a.reader.call(t, approvalPath+"change", q, 200)
	p.outcome = "APPLIED"
	got := approvalConfirm(t, a.reader, entryAction(result, "CHECK"))
	if got["execution"] != "APPLIED" || len(p.calls) != 2 || p.calls[1].Mode != "CHECK" || p.calls[0].Identity != p.calls[1].Identity || p.calls[0].Attempt != p.calls[1].Attempt {
		t.Fatal("重启后重复派发或回执未落库")
	}
}

// TestPERExecutionRace 两个窗口同时领取一条已批准指令。
func TestPERExecutionRace(t *testing.T) {
	a := approvalSetup(t)
	out := executionReady(t, a)
	p := entryProbe()
	p.install(a.reader)
	calls := []object{pendingAction(t, a.reader, entryAction(out, "DISPATCH")), pendingAction(t, a.reader, entryAction(out, "DISPATCH"))}
	got := a.raceEntries(calls)
	row := a.db.Client.HcmExecution.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if !slices.Equal(got, []int{200, 409}) || row.AttemptNo != 1 || row.State != "CHECKING" || len(p.calls) != 1 {
		t.Fatal("重复投递", got, row.State)
	}
}

// raceEntries 两个请求在独立的回环连接中使用同一旧版本。
func (a *approvalEnv) raceEntries(calls []object) []int {
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	codes := make(chan int, 2)
	start := make(chan struct{})
	for _, q := range calls {
		go func() {
			<-start
			code, _ := personnelPost(srv, a.reader.token, approvalPath+"change", q)
			codes <- code
		}()
	}
	// 两次真实回环请求基于同一版本竞争。
	close(start)
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	return got
}

// TestPERExecutionAdopt 业务效果和权威执行回执不能分开提交。
func TestPERExecutionAdopt(t *testing.T) {
	a := approvalSetup(t)
	out := executionReady(t, a)
	p := entryProbe()
	p.outcome = "APPLIED"
	p.install(a.reader)
	q := entryAction(out, "DISPATCH")
	approvalConfirm(t, a.reader, q)
	after := a.reader.call(t, approvalPath+"change", q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e, c := db.HcmExecution.Query().OnlyX(ctx), db.HcmPerClaim.Query().OnlyX(ctx)
	// 来源采用、效果和指令都能回指同一修订。
	result := db.HcmPerEffect.Query().OnlyX(ctx)
	if after["execution"] != "APPLIED" || len(p.calls) != 1 || c.State != "APPLIED" || e.ID != result.ExecutionID || c.Digest != result.Digest || result.ResultRef != *e.ResultRef {
		t.Fatal("没有原子登记权威结果")
	}
}
