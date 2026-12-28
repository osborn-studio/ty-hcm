// 正式离职经停权确认后按最后一份结清结果复判，另一公司的原件独立保留。
package server_test

import (
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0056FormalExitSettlement 两家公司分别上传原件，第一份工作走正式离职确认。
func TestPER0056FormalExitSettlement(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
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
	pending := db.HcmPerFollowup.Query().Where(f.EmploymentID(a.job.ID), f.Routing("MANUAL"), f.Status("VERIFY"), f.ClosedAtIsNil()).Order(ent.Asc(f.FieldID)).IDsX(a.ctx)
	require.Len(t, pending, 7)
	j := newJournalServer56()
	// 用与真实跟进相同的隔离库上游结果边界，不代造投递或回执。
	a.settledInput56(t, pending[:6])
	require.Zero(t, a.sweep56(t, j, due.At))
	a.checkRetained56(t)
	a.settledInput56(t, pending[6:])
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

// settledInput56 仅在测试中模拟尚未接入的上游核结结果，沿用真实七项的身份、版本和来源。
func (a *formalExit52) settledInput56(t *testing.T, ids []int64) {
	t.Helper()
	n := a.db.Client.HcmPerFollowup.Update().Where(f.IDIn(ids...), f.EmploymentID(a.job.ID), f.Routing("MANUAL"), f.Status("VERIFY"), f.Edition(1),
		f.SupersededAtIsNil(), f.ClosedAtIsNil(), f.ProofRefNEQ("")).SetStatus("CLOSED").SetClosedAt(a.last.AddDate(0, 0, 2)).AddVersion(1).SaveX(a.ctx)
	require.Equal(t, len(ids), n)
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

// requireProof56 只改 CLOSED 且沿用待核引用时，原件仍须完整保留。
func (a *formalExit52) requireProof56(t *testing.T, j *journalServer56, at time.Time, ids []int64) {
	t.Helper()
	require.Zero(t, a.sweep56(t, j, at))
	require.Empty(t, j.events)
	a.checkRetained56(t)
	// 只有最后一项缺据也要停删，证据齐全后再验证截止前一瞬。
	a.proveSettlement56(t, ids[:6])
	require.Zero(t, a.sweep56(t, j, at))
	a.checkRetained56(t)
	a.proveSettlement56(t, ids[6:])
	require.Zero(t, a.sweep56(t, j, at.Add(-time.Nanosecond)))
	require.Empty(t, j.events)
}

// proveSettlement56 合成上游核结结果按原登记身份批量写入，不开启真实核结或投递。
func (a *formalExit52) proveSettlement56(t *testing.T, ids []int64) {
	t.Helper()
	tx, err := a.db.Client.Tx(a.ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	rows := tx.HcmPerFollowup.Query().Where(f.IDIn(ids...), f.Status("CLOSED")).AllX(a.ctx)
	require.Len(t, rows, len(ids))
	doc := tx.HcmPerDocket.Query().Where(d.RevisionID(rows[0].RevisionID)).OnlyX(a.ctx)
	owners, err := data.FollowupOwners(a.ctx, tx, doc, rows)
	ensure(t, err)
	// 一份核结清单逐条记录办结事项、责任人和命令。
	const proof = "synthetic-exit-settlement"
	tx.HcmPerFollowup.Update().Where(f.IDIn(ids...)).SetProofRef(proof).ExecX(a.ctx)
	var inputs []purgefixture.Settlement
	for _, r := range rows {
		owner := owners[r.ID]
		r.Version--
		inputs = append(inputs, purgefixture.Settlement{Row: r, Member: owner.Member, Binding: owner.Binding, Actor: owner.Key, Proof: proof})
	}
	a.recordSettlements56(t, tx, inputs)
	ensure(t, tx.Commit())
}

// recordSettlements56 按原事项顺序关联批量返回的命令，逐条写证据。
func (a *formalExit52) recordSettlements56(t *testing.T, tx *ent.Tx, inputs []purgefixture.Settlement) {
	t.Helper()
	var commands []*ent.HcmCommandCreate
	for _, v := range inputs {
		commands = append(commands, v.Command(t, tx))
	}
	saved := tx.HcmCommand.CreateBulk(commands...).SaveX(a.ctx)
	var evidence []*ent.HcmPerEvidenceCreate
	for i, v := range inputs {
		evidence = append(evidence, v.Evidence(t, tx, saved[i].ID))
	}
	tx.HcmPerEvidence.CreateBulk(evidence...).ExecX(a.ctx)
}
