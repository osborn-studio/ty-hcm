// 结果由外部处理方掌握时，后台只按原编号查询。已经生效的只补结果，还不确定的保持核对中，绝不再派发。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// probedEntry 已经派发给外部处理方、回执丢失的到岗单。
type probedEntry struct {
	*registeredExecution                 // 原单和办理人
	p                    *executionProbe // 外部处理方
	sent                 object          // 页面发出的到岗请求
}

// probed17 首次派发已经提交，处理方没有回执，单据停在核对中。
func probed17(t *testing.T) *probedEntry {
	t.Helper()
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival0017(t)
	// 处理方收到派发，但没有给出结果。
	p := entryProbe()
	p.install(a.reader)
	q := pendingAction(t, a.reader, entryAction(a.ready, "DISPATCH"))
	require.Equal(t, "CHECKING", a.reader.call(t, approvalPath+"change", q, 200)["execution"])
	require.Len(t, p.calls, 1)
	s := &probedEntry{a, p, q}
	ageExecution(t, a.db.Client, s.execution(t).ID)
	return s
}

// execution 读取本单唯一的执行记录。
func (s *probedEntry) execution(t *testing.T) *ent.HcmExecution {
	t.Helper()
	return s.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(s.before.ID)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
}

// requireAsked 每次只用原编号和原尝试号查询，没有第二次派发。
func (s *probedEntry) requireAsked(t *testing.T, checks int) {
	t.Helper()
	require.Len(t, s.p.calls, 1+checks)
	for _, c := range s.p.calls[1:] {
		require.Equal(t, "CHECK", c.Mode)
		require.Equal(t, s.p.calls[0].Identity, c.Identity)
		require.Equal(t, s.p.calls[0].Attempt, c.Attempt)
	}
}

// TestPER0017ResumeApplied 处理方还不能确定时不动，确认已生效后只补记结果。
func TestPER0017ResumeApplied(t *testing.T) {
	s := probed17(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	before, commands := s.execution(t), db.HcmCommand.Query().CountX(ctx)
	job := directory.WithEntryProcessor(t.Context(), s.p)
	s.p.outcome = "UNKNOWN"
	s.round(job, t, 0)
	s.requireAsked(t, 1)
	requirePostponed(t, db, before)
	// 已经生效的只补结果，命令和尝试都不增加。
	s.p.outcome = "APPLIED"
	s.round(job, t, 1)
	s.requireAsked(t, 2)
	s.requireRecorded(t, commands)
	s.round(job, t, 0)
	s.requireAsked(t, 2)
}

// requireRecorded 结果记在原尝试上，只补一份生效凭据，本地没有另外建档或发号。
func (s *probedEntry) requireRecorded(t *testing.T, commands int) {
	t.Helper()
	db := s.db.Client
	e := s.execution(t)
	require.Equal(t, "APPLIED", e.State)
	require.EqualValues(t, 1, e.AttemptNo)
	require.NotNil(t, e.ReceiptKey)
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, commands, db.HcmCommand.Query().CountX(ctx))
	require.Len(t, resumeEvents(t, db), 1)
	require.Equal(t, 1, db.HcmPerEffect.Query().CountX(ctx))
	require.Zero(t, db.HcmPerPerson.Query().CountX(ctx)+db.HcmPerEmployment.Query().CountX(ctx)+db.HcmPerIdentifier.Query().CountX(ctx))
}

// TestPER0017ResumeSealed 处理方证实没有生效时转受阻，由处理人决定继续还是终止。
func TestPER0017ResumeSealed(t *testing.T) {
	s := probed17(t)
	s.p.outcome = "NOT_APPLIED"
	s.round(directory.WithEntryProcessor(t.Context(), s.p), t, 1)
	s.requireAsked(t, 1)
	require.Equal(t, "BLOCKED", s.execution(t).State)
	noOnboard(t, s.approvalEnv)
}
