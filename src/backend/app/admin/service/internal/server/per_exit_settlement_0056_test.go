// 正式离职经停权确认后按最后一份结清结果复判，另一公司的原件独立保留。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0056FormalExitSettlement 两家公司分别上传原件，第一份工作走正式离职确认。
func TestPER0056FormalExitSettlement(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(items []object) []object { return followupHandleExtend(formalExitCatalog52(items)) }})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	a.grant52(t, a.maker.User.UserID, "handle")
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	// 未结先拦截，到期清除后再核对仍在职公司的两份独立密文。
	a.settlementBoundary56(t)
	a.openOther56(t, second)
}

// originals56 由正式入职原单定位两份原件，禁止根据同人或同名猜测。
func (a *formalExit52) originals56(t *testing.T, job *ent.HcmPerEmployment) []int64 {
	t.Helper()
	doc := a.db.Client.HcmPerDocket.Query().Where(d.RevisionID(job.RevisionID), d.Kind("ENTRY"), d.PersonID(job.PersonID)).OnlyX(a.ctx)
	var form data.FormContent
	ensure(t, json.Unmarshal(doc.Form, &form))
	require.NotEmpty(t, form.Originals.Files)
	return []int64{form.Originals.Files[0].Secret, form.Card.Secret}
}

// settlementBoundary56 缺最后一项时越过截止也不清，全结后核对截止前后及重放。
func (a *formalExit52) settlementBoundary56(t *testing.T) {
	t.Helper()
	db, ids := a.db.Client, a.originals56(t, a.job)
	due, err := (per.RetentionClock{Zone: a.book.TimeZone}).Work(a.last.Format(time.DateOnly), per.ExitCorrection{})
	ensure(t, err)
	pending := db.HcmPerFollowup.Query().Where(f.EmploymentID(a.job.ID), f.Routing("MANUAL"), f.Status("VERIFY"), f.ClosedAtIsNil(), f.Edition(1), f.SupersededAtIsNil(), f.ProofRefNEQ("")).Order(ent.Asc(f.FieldID)).IDsX(a.ctx)
	require.Len(t, pending, 7)
	j := newJournalServer56()
	// 责任人从正式详情逐项取得当前版本。
	items := a.settlementItems56(t, pending)
	a.settledInput56(t, items[:6])
	require.Zero(t, a.sweep56(t, j, due.At))
	a.checkRetained56(t)
	a.settledInput56(t, items[6:])
	require.Zero(t, a.sweep56(t, j, due.At.Add(-time.Nanosecond)))
	require.Empty(t, j.events)
	// 初始登记和七项关闭状态均在，但缺办结证据。
	a.requireProof56(t, j, due.At, pending)
	require.Positive(t, a.sweep56(t, j, due.At))
	require.Equal(t, 2, db.HcmPerSecret.Query().Where(s.IDIn(ids...), s.EraseState("PURGED"), s.PurgedAtNotNil(), s.CipherIsNil(), s.ObjectKeyIsNil()).CountX(a.ctx))
	water := j.latest
	require.Zero(t, a.sweep56(t, j, due.At.Add(time.Hour)))
	require.Equal(t, water, j.latest)
}

// settlementItems56 核对正式详情的七个系统来源和当前负责人。
func (a *formalExit52) settlementItems56(t *testing.T, pending []int64) []object {
	t.Helper()
	detail := postFollowup38(t, a.reader, followupCall38{"detail", object{"caseId": a.ready["caseId"]}}, 200)
	var items []object
	var ids []int64
	var kinds []string
	for _, raw := range detail["items"].([]any) {
		item := raw.(object)
		require.Equal(t, "VERIFY", item["status"])
		require.Equal(t, "MANUAL", item["routing"])
		require.Equal(t, fmt.Sprint(a.maker.User.MembershipID), item["ownerMemberId"])
		// 身份、来源及版本都取自跟进详情。
		ids = append(ids, mustID38(t, fmt.Sprint(item["id"])))
		kinds = append(kinds, fmt.Sprint(item["kind"]))
		items = append(items, item)
	}
	require.ElementsMatch(t, pending, ids)
	require.ElementsMatch(t, []string{"SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "PAY"}, kinds)
	return items
}

// settledInput56 逐项经责任人办结入口提交独立核验凭据。
func (a *formalExit52) settledInput56(t *testing.T, items []object) {
	t.Helper()
	var ids []int64
	for _, item := range items {
		body := object{"caseId": a.ready["caseId"], "followupId": item["id"], "expectedEdition": item["edition"], "expectedVersion": item["version"], "proofRef": "verified-" + rand.Text(), "requestId": rand.Text()}
		closed := postFollowup38(t, a.reader, followupCall38{"close", body}, 200)
		require.Equal(t, "CLOSED", closed["status"])
		require.Equal(t, item["id"], closed["followupId"])
		ids = append(ids, mustID38(t, fmt.Sprint(item["id"])))
	}
	// 按本组主键核实已关闭的行与办结证据。
	db := a.db.Client
	require.Equal(t, len(ids), db.HcmPerFollowup.Query().Where(f.IDIn(ids...), f.Status("CLOSED"), f.ClosedAtNotNil()).CountX(a.ctx))
	require.Equal(t, len(ids), db.HcmPerEvidence.Query().Where(e.FollowupIDIn(ids...), e.ProofKind("MANUAL_CHECK")).CountX(a.ctx))
}

// sweep56 不可归类的非证卡用途保留待处理告警，其他错误必须失败。
func (a *formalExit52) sweep56(t *testing.T, j *journalServer56, at time.Time) int {
	t.Helper()
	n, err := service.RunDuePurgesWith(a.ctx, a.db.Client, a.keys, service.DuePurgeDeps{At: at, Journal: j})
	if err != nil {
		require.True(t, errors.Is(err, data.ErrPurgePending), "%v", err)
	}
	return n
}

// openOther56 仅验读另一份工作登记的合成密文，立即清空内容。
func (a *formalExit52) openOther56(t *testing.T, job *ent.HcmPerEmployment) {
	t.Helper()
	rows := a.db.Client.HcmPerSecret.Query().Where(s.IDIn(a.originals56(t, job)...), s.EraseState("OPEN"), s.EraseEpoch(0), s.CipherNotNil()).AllX(a.ctx)
	require.Len(t, rows, 2)
	for _, row := range rows {
		reader := a.keys.Reader(row.TenantID, row.Item, row.KeyVersion)
		require.NotNil(t, reader)
		body, err := reader.Open(envelope.SecretRef{Tenant: row.TenantID, UID: row.UID, Item: row.Item, Version: row.KeyVersion}, *row.Cipher)
		size := len(body)
		clear(body)
		ensure(t, err)
		require.Positive(t, size)
	}
}

// requireProof56 仅在清扫读取时模拟办结证据缺失，不改动原始登记、命令或办结结果。
func (a *formalExit52) requireProof56(t *testing.T, j *journalServer56, at time.Time, ids []int64) {
	t.Helper()
	hidden := ids
	a.db.Client.HcmPerEvidence.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if rows, ok := q.(*ent.HcmPerEvidenceQuery); ok && len(hidden) > 0 {
				rows.Where(e.Or(e.ProofKindIsNil(), e.ProofKindNEQ("MANUAL_CHECK"), e.FollowupIDIsNil(), e.FollowupIDNotIn(hidden...)))
			}
			return next.Query(ctx, q)
		})
	}))
	require.Zero(t, a.sweep56(t, j, at))
	require.Empty(t, j.events)
	a.checkRetained56(t)
	// 只有最后一项缺据也要停删，证据齐全后再验证截止前一瞬。
	hidden = ids[6:]
	require.Zero(t, a.sweep56(t, j, at))
	a.checkRetained56(t)
	hidden = nil
	require.Zero(t, a.sweep56(t, j, at.Add(-time.Nanosecond)))
	require.Empty(t, j.events)
}
