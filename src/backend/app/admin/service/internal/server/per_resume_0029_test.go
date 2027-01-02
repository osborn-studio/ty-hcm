// 已批准的档案合并在执行时中断，后台沿用原确认人和原命令接着办，一张失败不影响另一张。
package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
)

// stalledPair 已经批准、执行时中断的合并单。
type stalledPair struct {
	x      *formal0037       // 隔离账套
	office *transferEnv      // 执行授权
	from   *ent.HcmPerPerson // 并入方
	to     *ent.HcmPerPerson // 保留方
	sent   object            // 页面发出的执行请求
}

// stalledPair29 合并写到一半失败一次并整体回滚，单据停在核对中。
func stalledPair29(t *testing.T) *stalledPair {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	office := pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	ap := pairReview29(t, x.checker, sent, "APPROVE")
	// 批准后由核对人执行，写合并清单时中断。
	failed := &atomic.Bool{}
	x.db.Client.HcmPerResolution.Use(failOnce(failed))
	action := pendingAction(t, x.checker, entryAction(ap, "DISPATCH"))
	require.Equal(t, "CHECKING", x.checker.call(t, approvalPath+"change", action, 200)["execution"])
	require.True(t, failed.Load())
	return &stalledPair{x, office, a, b, action}
}

// execution 读取合并单的执行记录。
func (s *stalledPair) execution(t *testing.T) *ent.HcmExecution {
	t.Helper()
	return s.x.db.Client.HcmExecution.Query().Where(hcmexecution.State("CHECKING")).OnlyX(s.x.ctx)
}

// TestPER0029ResumeMerge 中断的合并接着办完，两份档案只归并一次，工号不重发。
func TestPER0029ResumeMerge(t *testing.T) {
	s := stalledPair29(t)
	x, db := s.x, s.x.db.Client
	id, owners := s.execution(t).ID, db.HcmPerStaffOwner.Query().CountX(x.ctx)
	x.untouched(t)
	ageExecution(t, db, id)
	x.resumed(t)
	e := db.HcmExecution.GetX(x.ctx, id)
	require.Equal(t, "APPLIED", e.State)
	require.EqualValues(t, 1, e.AttemptNo)
	// 只改归属，号主数量不变，页面按原请求读到办成。
	alias := db.HcmPerPerson.GetX(x.ctx, s.from.ID)
	require.Equal(t, "MERGED", alias.State)
	require.Equal(t, s.to.ID, *alias.CanonicalID)
	require.Equal(t, owners, db.HcmPerStaffOwner.Query().CountX(x.ctx))
	s.requireOnce(t)
	require.Len(t, resumeEvents(t, db), 1)
	require.Equal(t, "APPLIED", x.checker.call(t, approvalPath+"change", s.sent, 200)["execution"])
	x.untouched(t)
	s.requireOnce(t)
}

// requireOnce 合并清单每项只有一行，都属于这一张单，没有重复登记。
func (s *stalledPair) requireOnce(t *testing.T) {
	t.Helper()
	rows := s.x.db.Client.HcmPerResolution.Query().AllX(s.x.ctx)
	require.NotEmpty(t, rows)
	seen := map[int32]bool{}
	for _, row := range rows {
		require.Equal(t, rows[0].RevisionID, row.RevisionID)
		require.False(t, seen[row.Ordinal])
		seen[row.Ordinal] = true
	}
}

// TestPER0029ResumeRevoked 合并的执行授权已收回时不代办，两份档案保持原样，单据转受阻。
func TestPER0029ResumeRevoked(t *testing.T) {
	s := stalledPair29(t)
	x, db := s.x, s.x.db.Client
	id := s.execution(t).ID
	revokePolicy11(t, x.approvalEnv, s.office.grant)
	ageExecution(t, db, id)
	x.resumed(t)
	require.Equal(t, "BLOCKED", db.HcmExecution.GetX(x.ctx, id).State)
	require.Zero(t, db.HcmPerResolution.Query().CountX(x.ctx))
	require.NotEqual(t, "MERGED", db.HcmPerPerson.GetX(x.ctx, s.from.ID).State)
}

// stalledArrival37 正式发单、审批并亲验，办理入职时中断一次，返回停在核对中的执行编号。
func (x *formal0037) stalledArrival37(t *testing.T, failed *atomic.Bool) int64 {
	t.Helper()
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	d = x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: d, before: x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	a.formalVisit0037(t, v)
	// 打开一次故障，正式办理整体回滚。
	failed.Store(false)
	require.Equal(t, "CHECKING", approvalConfirm(t, a.officer, entryAction(ap, "DISPATCH"))["execution"])
	require.True(t, failed.Load())
	x.people++
	return x.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).OnlyX(x.ctx).ID
}

// failRevision 指定单据的任职资料每次都写不进去，其他单据不受影响。
func failRevision(db *ent.Client, revision int64) {
	db.HcmPerEmployment.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if got, _ := m.Field("revision_id"); got == revision {
				return nil, errors.New("合成单张写入故障")
			}
			return next.Mutate(ctx, m)
		})
	})
}

// TestPER0037ResumeIsolated 两张入职单都中断，其中一张一直办不了，另一张照常办完。
func TestPER0037ResumeIsolated(t *testing.T) {
	x := startFormal0037(t)
	db := x.db.Client
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	// 平时不出故障，只在两次办理时各中断一次。
	failed := &atomic.Bool{}
	failed.Store(true)
	db.HcmPerEffect.Use(failOnce(failed))
	bad, good := x.stalledArrival37(t, failed), x.stalledArrival37(t, failed)
	ageExecution(t, db, bad)
	ageExecution(t, db, good)
	revision := db.HcmExecution.GetX(x.ctx, bad).RevisionID
	failRevision(db, revision)
	n, err := x.resumeOnce(t.Context())
	// 本轮有失败也照样报出办成的条数。
	require.Error(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, "CHECKING", db.HcmExecution.GetX(x.ctx, bad).State)
	require.NotNil(t, db.HcmExecution.GetX(x.ctx, bad).LastCheckedAt)
	require.Equal(t, "APPLIED", db.HcmExecution.GetX(x.ctx, good).State)
	require.Len(t, resumeEvents(t, db), 1)
}
