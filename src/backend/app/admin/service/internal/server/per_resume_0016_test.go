// 到岗已受理、办理中断的单据，由后台按原编号核对，没有生效的沿用原确认人和原命令接着办完。
package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// stalledEntry 已经受理、正式办理中断的到岗单。
type stalledEntry struct {
	*registeredExecution        // 原单、授权和办理人
	sent                 object // 页面发出的到岗请求
	accepted             object // 页面收到的受理回执
}

// stalled16 第一次正式办理在末尾失败一次并整体回滚，单据停在核对中。
func stalled16(t *testing.T) *stalledEntry {
	t.Helper()
	a := arrivalOwner16(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	failed := failOnboardAudit(a.approvalEnv)
	q := pendingAction(t, a.officer, entryAction(a.ready, "DISPATCH"))
	got := a.officer.call(t, approvalPath+"change", q, 200)
	require.True(t, failed.Load())
	require.Equal(t, "CHECKING", got["execution"])
	return &stalledEntry{a, q, got}
}

// execution 读取本单唯一的执行记录。
func (s *stalledEntry) execution(t *testing.T) *ent.HcmExecution {
	t.Helper()
	return s.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(s.before.ID)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
}

// ageExecution 把登记时间改早两分钟，相当于已经等了两分钟，其余内容不动。
func ageExecution(t *testing.T, db *ent.Client, id int64) {
	t.Helper()
	db.HcmExecution.UpdateOneID(id).SetUpdatedAt(time.Now().UTC().Add(-2 * time.Minute)).ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// resumeOnce 按定时任务的系统视图跑一轮，资料仓储与页面办理同一份。
func (f *fixture) resumeOnce(ctx context.Context) (int, error) {
	return f.platform.ResumePersonnel(viewer.NewSystemViewerContext(ctx), f.db.Client)
}

// requirePostponed 状态和版本不动，只记下核对过的时间，也没有留下办理记录。
func requirePostponed(t *testing.T, db *ent.Client, before *ent.HcmExecution) {
	t.Helper()
	e := db.HcmExecution.GetX(viewer.NewSystemViewerContext(t.Context()), before.ID)
	require.Equal(t, "CHECKING", e.State)
	require.Equal(t, before.Version, e.Version)
	require.NotNil(t, e.LastCheckedAt)
	require.Empty(t, resumeEvents(t, db))
}

// haltOnce 第一次写到最后一类资料时先执行 halt 再让写入失败，相当于办到一半停机或页面断开。
func haltOnce(db *ent.Client, halt func()) *atomic.Bool {
	var halted atomic.Bool
	db.HcmPerChange.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !halted.Swap(true) {
				halt()
				return nil, errors.Join(context.Canceled, ctx.Err())
			}
			return next.Mutate(ctx, m)
		})
	})
	return &halted
}

// round 跑一轮，核对有了明确结果的单数。
func (f *fixture) round(ctx context.Context, t *testing.T, want int) {
	t.Helper()
	n, err := f.resumeOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, want, n)
}

// resumed 跑一轮正好有一张有了结果。
func (f *fixture) resumed(t *testing.T) { t.Helper(); f.round(t.Context(), t, 1) }

// untouched 跑一轮没有单据可办。
func (f *fixture) untouched(t *testing.T) { t.Helper(); f.round(t.Context(), t, 0) }

// resumeEvents 取出后台接着办留下的事件。
func resumeEvents(t *testing.T, db *ent.Client) []*ent.HcmEvent {
	t.Helper()
	return db.HcmEvent.Query().Where(hcmevent.EventCode("PER_RESUME")).Order(ent.Asc(hcmevent.FieldID)).AllX(viewer.NewSystemViewerContext(t.Context()))
}

// requireResumed 只办成一次，操作人仍是原确认人，没有新增命令。
func (s *stalledEntry) requireResumed(t *testing.T) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := s.execution(t)
	require.Equal(t, "APPLIED", e.State)
	require.EqualValues(t, 1, e.AttemptNo)
	verifyOnboard(t, s.approvalEnv)
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(s.sent["requestId"].(string))).OnlyX(ctx)
	events := resumeEvents(t, db)
	require.Len(t, events, 1)
	requireResumeEvent(t, events[0], cmd)
	// 页面按原请求号回读到办成的结果。
	read := object{"caseId": fmt.Sprint(s.before.CaseID), "requestId": s.sent["requestId"], "resultOnly": true}
	require.Equal(t, "APPLIED", s.officer.call(t, arrivalPath42+"detail", read, 200)["executionState"])
	require.Equal(t, "APPLIED", s.officer.call(t, approvalPath+"change", s.sent, 200)["execution"])
}

// requireResumeEvent 操作人记原确认人，另注明是系统接着办理和触发时间。
func requireResumeEvent(t *testing.T, row *ent.HcmEvent, cmd *ent.HcmCommand) {
	t.Helper()
	require.Equal(t, cmd.ID, *row.CommandID)
	require.Equal(t, cmd.ActorKey, row.ActorKey)
	require.Equal(t, cmd.ObjectKey, row.ObjectKey)
	require.NotNil(t, row.ExecutorKey)
	require.Equal(t, "PER_RESUME", *row.ExecutorKey)
	var detail struct {
		Note      string    `json:"note"`      // 说明
		Triggered time.Time `json:"triggered"` // 触发时间
	}
	require.NoError(t, json.Unmarshal(row.Details, &detail))
	require.Equal(t, "系统接着办理", detail.Note)
	require.WithinDuration(t, time.Now(), detail.Triggered, 5*time.Minute)
}

// TestPER0016ResumeArrival 不到一分钟的不动，满一分钟后沿用原命令办完，再跑一轮不重复。
func TestPER0016ResumeArrival(t *testing.T) {
	s := stalled16(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := s.execution(t)
	s.untouched(t)
	require.Equal(t, before.Version, s.execution(t).Version)
	noOnboard(t, s.approvalEnv)
	require.Empty(t, resumeEvents(t, db))
	// 满一分钟后办完，命令数不变。
	ageExecution(t, db, before.ID)
	commands := db.HcmCommand.Query().CountX(ctx)
	buf := captureLog(t)
	s.resumed(t)
	require.Equal(t, commands, db.HcmCommand.Query().CountX(ctx))
	s.requireResumeLog(t, buf.String())
	s.requireResumed(t)
	s.requireResumeRecord(t)
	s.untouched(t)
	s.requireResumed(t)
}

// requireResumeRecord 办理人能在办理记录里看到系统接着办过，本人页不显示。
func (s *stalledEntry) requireResumeRecord(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	for _, self := range []bool{false, true} {
		tx, err := s.db.Client.Tx(ctx)
		require.NoError(t, err)
		page, err := directory.EntryRecords(ctx, tx, tx.HcmPerDocket.GetX(ctx, s.docket.ID), self)
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
		// 只数系统接着办理的那一类。
		shown := 0
		for _, row := range page.Records {
			if row.Action == "系统接着办理" {
				shown++
			}
		}
		// 办理记录恰好一条，本人页一条也没有。
		require.Equal(t, map[bool]int{false: 1, true: 0}[self], shown)
	}
}

// requireResumeLog 每单一条，只有类别、单据编号和追踪号。
func (s *stalledEntry) requireResumeLog(t *testing.T, raw string) {
	t.Helper()
	rows := deliveryRows(t, raw)
	require.Len(t, rows, 1)
	require.Equal(t, "OK", rows[0]["result"])
	require.EqualValues(t, s.before.CaseID, rows[0]["case"])
	require.NotEmpty(t, rows[0]["traceId"])
	for _, secret := range []string{"合成", "人事代理", s.sent["requestId"].(string)} {
		require.NotContains(t, raw, secret)
	}
}

// TestPER0016ResumeRevoked 确认人或原经办的授权已收回时不代办，单据转受阻并能在工作台看到。
func TestPER0016ResumeRevoked(t *testing.T) {
	for _, item := range []string{"per.execute", "per.entry"} {
		t.Run(item, func(t *testing.T) {
			s := stalled16(t)
			db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
			s.withdraw(t, item)
			ageExecution(t, db, s.execution(t).ID)
			s.resumed(t)
			noOnboard(t, s.approvalEnv)
			e := s.execution(t)
			// 原因类别、尝试号和当前受阻依据都在，处理人可以继续或终止。
			require.Equal(t, "BLOCKED", e.State)
			require.NotNil(t, e.IssueCode)
			require.EqualValues(t, 1, e.AttemptNo)
			require.NotNil(t, db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID)
			// 受阻只登记一次，操作人仍是原确认人。
			require.Len(t, resumeEvents(t, db), 1)
			s.untouched(t)
		})
	}
}

// withdraw 到岗受理后收回确认人的办理权，或原经办人的入职权。
func (s *stalledEntry) withdraw(t *testing.T, item string) {
	t.Helper()
	q := s.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID(item))
	if item == "per.entry" {
		q.Where(hcmdirectgrant.MembershipID(s.docket.OwnerMember))
	}
	g := q.OnlyX(viewer.NewSystemViewerContext(t.Context()))
	r := directRequest(t, s.fixture, float64(g.UserID), "REVOKE")
	r["recordId"], r["recordVersion"] = g.ID, g.Version
	directCommit(t, s.fixture, r)
}

// TestPER0016ResumeDisabled 确认人账号已停用时不代办，仍能登记受阻。
func TestPER0016ResumeDisabled(t *testing.T) {
	s := stalled16(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute")).OnlyX(ctx)
	editorAction(t, s.fixture, float64(g.UserID), "DISABLE")
	ageExecution(t, db, s.execution(t).ID)
	s.resumed(t)
	require.Equal(t, "BLOCKED", s.execution(t).State)
	noOnboard(t, s.approvalEnv)
}

// TestPER0016ResumeRace 两个实例同时核对只办成一次。
func TestPER0016ResumeRace(t *testing.T) {
	s := stalled16(t)
	db := s.db.Client
	ageExecution(t, db, s.execution(t).ID)
	var done atomic.Int32
	var wait sync.WaitGroup
	start := make(chan struct{})
	// 两边等同一个信号，尽量同时开始。
	for range 2 {
		wait.Go(func() {
			<-start
			n, err := s.resumeOnce(t.Context())
			assert.NoError(t, err)
			done.Add(int32(n))
		})
	}
	close(start)
	wait.Wait()
	// 后到的一方发现已经办完，不计数也不报错。
	require.EqualValues(t, 1, done.Load())
	s.requireResumed(t)
}

// TestPER0016ResumeCheck 后台核对时页面也在点查询，只能有一个结果，不会一边受阻一边建档。
func TestPER0016ResumeCheck(t *testing.T) {
	s := stalled16(t)
	db := s.db.Client
	ageExecution(t, db, s.execution(t).ID)
	check := pendingAction(t, s.officer, entryAction(s.accepted, "CHECK"))
	start, code := make(chan struct{}), make(chan int, 1)
	go func() {
		<-start
		code <- personnelHTTPCode(t, s.officer, approvalPath+"change", check)
	}()
	close(start)
	// 谁先取到锁都可以，后台不能因此报错。
	_, err := s.resumeOnce(t.Context())
	require.NoError(t, err)
	s.requireOneResult(t, <-code)
}

// requireOneResult 页面先到就是受阻，后台先到就是办成，输的一方不留任何痕迹。
func (s *stalledEntry) requireOneResult(t *testing.T, got int) {
	t.Helper()
	e := s.execution(t)
	require.EqualValues(t, 1, e.AttemptNo)
	if e.State == "APPLIED" {
		require.Equal(t, http.StatusConflict, got)
		verifyOnboard(t, s.approvalEnv)
		return
	}
	// 页面先查的，后台没有留下记录。
	require.Equal(t, http.StatusOK, got)
	require.Equal(t, "BLOCKED", e.State)
	require.Empty(t, resumeEvents(t, s.db.Client))
	noOnboard(t, s.approvalEnv)
}

// TestPER0016ResumeRestart 核对到一半停机时整体回滚，仍是核对中，重启后接着办完。
func TestPER0016ResumeRestart(t *testing.T) {
	s := stalled16(t)
	db := s.db.Client
	before := s.execution(t)
	ageExecution(t, db, before.ID)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	halted := haltOnce(db, stop)
	// 停机这一轮什么都没留下。
	n, err := s.resumeOnce(ctx)
	require.True(t, halted.Load())
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, n)
	require.Equal(t, before.Version, s.execution(t).Version)
	require.Equal(t, "CHECKING", s.execution(t).State)
	require.Empty(t, resumeEvents(t, db))
	noOnboard(t, s.approvalEnv)
	// 重启后按原编号接着办。
	s.resumed(t)
	s.requireResumed(t)
}

// dropped 发出请求后页面中途断开，不看也不保留任何回执。
func (f *fixture) dropped(ctx context.Context, t *testing.T, path string, input object) {
	t.Helper()
	body, err := json.Marshal(input)
	ensure(t, err)
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/admin/v1/"+path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Content-Type", "application/json")
	f.http.ServeHTTP(httptest.NewRecorder(), r)
}

// TestPER0016ResumeLostReply 受理已提交、页面断开没有收到回执，后台接着办完，页面按原请求号查得到。
func TestPER0016ResumeLostReply(t *testing.T) {
	a := arrivalOwner16(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	q := pendingAction(t, a.officer, entryAction(a.ready, "DISPATCH"))
	db := a.db.Client
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	left := haltOnce(db, leave)
	// 页面没有拿到任何回执，只有本地的请求号。
	a.officer.dropped(ctx, t, approvalPath+"change", q)
	require.True(t, left.Load())
	s := &stalledEntry{registeredExecution: a, sent: q}
	require.Equal(t, "CHECKING", s.execution(t).State)
	noOnboard(t, a.approvalEnv)
	ageExecution(t, db, s.execution(t).ID)
	s.resumed(t)
	s.requireResumed(t)
}

// TestPER0016ResumeFault 数据库故障不当成没生效，单据保持核对中，排到后面下一轮再办。
func TestPER0016ResumeFault(t *testing.T) {
	s := stalled16(t)
	db := s.db.Client
	before := s.execution(t)
	ageExecution(t, db, before.ID)
	failed := failOnboardAudit(s.approvalEnv)
	buf := captureLog(t)
	n, err := s.resumeOnce(t.Context())
	require.True(t, failed.Load())
	require.Error(t, err)
	require.Zero(t, n)
	requirePostponed(t, db, before)
	noOnboard(t, s.approvalEnv)
	require.NotContains(t, buf.String(), "模拟入职变更审计失败")
	// 故障过去后照常办完。
	s.resumed(t)
	s.requireResumed(t)
}
