// 交接跟进与终止、重开并发时按同一企业锁串行，先锁原单修订执行再锁跟进。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// httpCall43 收敛一次并发 HTTP 入口调用。
type httpCall43 struct {
	f    *fixture // 已登录身份
	path string   // 入口路径
	body object   // 请求正文
}

// reissueRace43 保存重开并发用例所需的原单、事项和当前办理人。
type reissueRace43 struct {
	x     *formal0037         // 正式启用夹具
	agent *fixture            // 负责跟进的在职 HR
	old   *ent.HcmPerDocket   // 已终止原单
	row   *ent.HcmPerFollowup // 本次未结事项
	item  object              // 页面回读版本
}

// followupHandleExtend 在既有目录上补交接经办动作，不改原有动作条件。
func followupHandleExtend(items []object) []object {
	states := []string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED", "APPROVING", "ARRIVAL", "COMPLETED", "ACTIVE", "EXIT"}
	return append(items, object{"id": "per.handle", "resource": "personnel", "action": "handle", "name": "交接经办", "objects": items[0]["objects"],
		"profile": object{"fields": object{"handover": []string{"read", "write"}}, "states": states}})
}

// TestPER0043FollowupTerminateRace 跟进办结与异动终止并发时串行完成，原单和各事实一致。
func TestPER0043FollowupTerminateRace(t *testing.T) {
	c, item := moveFollowupFixture43(t)
	c.lock(t)
	blocked := approvalConfirm(t, c.officer, entryAction(c.ready, "BLOCK"))
	require.Equal(t, "BLOCKED", blocked["execution"])
	term := pendingAction(t, c.officer, endRequest(blocked))
	closeBody := object{"caseId": fmt.Sprint(c.row.CaseID), "followupId": item["id"], "expectedEdition": item["edition"],
		"expectedVersion": item["version"], "proofRef": "closed-concurrent", "requestId": rand.Text()}
	codes := raceHTTP43(t, httpCall43{c.reader, followupPath38 + "close", closeBody}, httpCall43{c.officer, approvalPath + "change", term})
	require.ElementsMatch(t, []int{200, 200}, codes)
	db, ctx := c.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "CLOSED", db.HcmPerFollowup.GetX(ctx, mustID38(t, fmt.Sprint(item["id"]))).Status)
	// 原执行确已终止，跟进变化没有反向覆盖异动结论。
	require.Equal(t, "TERMINATED", db.HcmExecution.Query().Where(hcmexecution.RevisionID(c.row.ID)).OnlyX(ctx).State)
}

// TestPER0043FollowupReissueRace 跟进办结与重开并发时都保留原单，重开只建一份新单。
func TestPER0043FollowupReissueRace(t *testing.T) {
	r := reissueSetup43(t)
	closeBody := object{"caseId": fmt.Sprint(r.old.CaseID), "followupId": fmt.Sprint(r.row.ID), "expectedEdition": r.item["edition"],
		"expectedVersion": r.item["version"], "proofRef": "closed-reissue", "requestId": rand.Text()}
	reissue := reissueRequest43(r.old)
	codes := raceHTTP43(t, httpCall43{r.agent, followupPath38 + "close", closeBody}, httpCall43{r.agent, reissuePath43, reissue})
	require.ElementsMatch(t, []int{200, 200}, codes)
	require.Equal(t, 1, r.x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.Kind("ENTRY"), hcmperdocket.CaseIDNEQ(r.old.CaseID)).CountX(r.x.ctx))
	require.Equal(t, "CLOSED", r.x.db.Client.HcmPerFollowup.GetX(r.x.ctx, r.row.ID).Status)
}

// reissueSetup43 准备已终止的原单、未结跟进和另一名在职经办。
func reissueSetup43(t *testing.T) *reissueRace43 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: followupHandleExtend})
	agent := x.approvalAgent(t, "entry", "verify", "handle")
	old, row := terminateAbsent43(t, x)
	return &reissueRace43{x: x, agent: agent, old: old, row: row, item: findItem43(t, agent, old.CaseID, row.ID)}
}

// terminateAbsent43 正式登记和终审后以未到终止原单，并登记一条未结事项。
func terminateAbsent43(t *testing.T, x *formal0037) (*ent.HcmPerDocket, *ent.HcmPerFollowup) {
	t.Helper()
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	perDirect(t, v.fixture, float64(x.maker.User.UserID), "execute")
	reasonVault0016(t, v.reader)
	q := cancel0017(ap, "NO_SHOW")
	q["reason"] = "已与本人及店长核实确实未到"
	require.Equal(t, "TERMINATED", approvalConfirm(t, v.reader, q)["execution"])
	old := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	require.Equal(t, "CANCELLED", old.Stage)
	return old, registerAbsentFollowup43(t, x, old)
}

// findItem43 从回读列表中定位刚登记的事项版本。
func findItem43(t *testing.T, f *fixture, caseID, id int64) object {
	t.Helper()
	detail := postFollowup38(t, f, followupCall38{"detail", object{"caseId": fmt.Sprint(caseID)}}, 200)
	for _, raw := range detail["items"].([]any) {
		if item := raw.(object); fmt.Sprint(item["id"]) == fmt.Sprint(id) {
			return item
		}
	}
	t.Fatal("未回读到交接事项")
	return nil
}

// moveFollowupFixture43 在真实异动上登记一条无下游的交接事项，责任人为原经办。
func moveFollowupFixture43(t *testing.T) (*closing0017, object) {
	t.Helper()
	c := followupMove43(t)
	row := registerFixture39(t, c.db.Client, moveRequest43(t, c))
	return c, findItem43(t, c.reader, c.row.CaseID, row.ID)
}

// moveRequest43 仓储夹具：从真实异动工作和原经办授权还原登记请求，不替代正式入口后的业务事实。
func moveRequest43(t *testing.T, c *closing0017) data.FollowupRequest {
	t.Helper()
	db, ctx := c.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(1), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, c.fixture, g.UserID, "handle")
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.EmploymentNo(c.job)).OnlyX(ctx)
	person := db.HcmPerPerson.GetX(ctx, job.PersonID)
	binding := db.HcmPersonBinding.GetX(ctx, g.BindingID)
	cmd := db.HcmCommand.Query().Where(hcmcommand.TenantID(1), hcmcommand.BookID(1), hcmcommand.ObjectKey(fmt.Sprintf("case:%d", c.row.CaseID))).Order(ent.Desc(hcmcommand.FieldID)).FirstX(ctx)
	episode := "WORK." + fmt.Sprint(job.ID)
	if job.EpisodeKey != nil {
		episode = *job.EpisodeKey
	}
	day, next := c.day.Format(time.DateOnly), c.day.AddDate(0, 0, 1).Format(time.DateOnly)
	// 测试夹具只登记人工交接，租约和命令仍由正式入口产生。
	return data.FollowupRequest{Source: perstore.FollowupSource{TenantID: 1, Episode: episode, Kind: "CUSTOM", Origin: "move-origin-43"},
		BookID: 1, CaseID: c.row.CaseID, RevisionID: c.row.ID, Company: job.EmployerKey, Subject: person.PersonKey, EmploymentID: job.ID,
		OwnerMember: int64(g.MembershipID), Period: orgfacts.Period{From: day, Until: next}, Zone: "Asia/Shanghai", Proof: "move-proof-43",
		At: time.Now().UTC(), Actor: data.FollowupActor{Member: int64(g.MembershipID), Binding: g.BindingID, Key: binding.PersonKey, Command: cmd.ID}}
}

// followupMove43 复用本店真实入职和异动批准，只扩展交接经办目录。
func followupMove43(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object { return followupHandleExtend(closingItems0017(items)) })
	officer := a.approvalAgent(t, "term_cancel_confirm", "term_execute", "term_terminate")
	reasonVault0016(t, officer)
	reasonVault0016(t, a.checker)
	// 取消、锁期和规则沿用既有异动测试夹具。
	perDirect(t, a.fixture, a.account, "term_cancel")
	a.allowPeriod(t, "", "")
	a.publishTerms(t)
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	draft := a.reader.call(t, termPath+"create", q, 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("term")).OnlyX(ctx)
	c := &closing0017{termEnv: a, officer: officer, row: r}
	c.registerAs(t, "TERM")
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	return c
}

// registerAbsentFollowup43 以正式未到事实和命令登记未结事项，不手插命令或报到。
func registerAbsentFollowup43(t *testing.T, x *formal0037, old *ent.HcmPerDocket) *ent.HcmPerFollowup {
	t.Helper()
	return registerFixture39(t, x.db.Client, absentRequest43(t, x, old))
}

// absentRequest43 从正式未到记录和原单还原稳定来源。
func absentRequest43(t *testing.T, x *formal0037, old *ent.HcmPerDocket) data.FollowupRequest {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	arr := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(old.CaseID), hcmperarrival.Kind("NO_SHOW")).OnlyX(ctx)
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(1), hcmdirectgrant.ItemID("per.handle")).OnlyX(ctx)
	binding := db.HcmPersonBinding.GetX(ctx, g.BindingID)
	cmd := db.HcmCommand.Query().Where(hcmcommand.TenantID(1), hcmcommand.BookID(1), hcmcommand.ObjectKey(fmt.Sprintf("case:%d", old.CaseID))).
		Order(ent.Desc(hcmcommand.FieldID)).FirstX(ctx)
	return data.FollowupRequest{Source: perstore.FollowupSource{TenantID: 1, Episode: arr.EpisodeKey, Kind: "CUSTOM", Origin: "reissue-origin-43"},
		BookID: old.BookID, CaseID: old.CaseID, RevisionID: old.RevisionID, Company: old.CompanyKey, Subject: old.SubjectKey,
		ArrivalID: arr.ID, OwnerMember: int64(g.MembershipID), Zone: "Asia/Shanghai", Proof: "absent-proof-43",
		At: time.Now().UTC(), Actor: data.FollowupActor{Member: int64(g.MembershipID), Binding: g.BindingID, Key: binding.PersonKey, Command: cmd.ID}}
}

// raceHTTP43 并发调用两个已登录入口，忙等按原请求重排后返回最终状态码。
func raceHTTP43(t *testing.T, first, second httpCall43) []int {
	t.Helper()
	var wait sync.WaitGroup
	codes := make([]int, 2)
	// 两个入口各自保持原登录身份与请求号。
	for i, call := range []httpCall43{first, second} {
		wait.Add(1)
		go func(i int, call httpCall43) {
			defer wait.Done()
			codes[i] = httpCodeRetry43(t, call)
		}(i, call)
	}
	wait.Wait()
	return codes
}

// httpCodeRetry43 只返回状态码，并发受理限额（429）时以同一请求号重排，服务故障不重试。
func httpCodeRetry43(t *testing.T, call httpCall43) int {
	t.Helper()
	for retry := 0; retry < 30; retry++ {
		// 繁忙不改变原请求内容，只按同一请求号等待重排。
		raw, err := json.Marshal(call.body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+call.path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+call.f.token)
		out := httptest.NewRecorder()
		call.f.http.ServeHTTP(out, req)
		if out.Code != 429 {
			return out.Code
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 429
}
