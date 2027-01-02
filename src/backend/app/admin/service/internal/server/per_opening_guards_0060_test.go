// 启用送核和采用分别验证本人回避、在办入职以及旧档核对事实的有效期。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0060OpeningLostCandidate 唯一同名候选正式更名后，原待核组不能当作从未命中。
func TestPER0060OpeningLostCandidate(t *testing.T) {
	x := openingNameEnv60(t)
	old := openFirst60(t, x)
	wireOpeningNameHTTP60(t, x)
	sent := submitOpeningName60(t, x, openingNameRow60("合成上级", "0007", "000099"))
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	require.Equal(t, old.PersonID, page.Items[0].CandidateId)
	// 模拟更名核准后的现档，保留原任务和待补证状态。
	x.db.Client.HcmPerPerson.UpdateOneID(old.PersonID).SetDisplayName("合成改名").AddVersion(1).ExecX(x.ctx)
	assertOpeningBlocked60(t, x, sent)
}

// TestPER0060OpeningExpiredMarker 无图判异后，唯一标记在名单采用前失效必须停下。
func TestPER0060OpeningExpiredMarker(t *testing.T) {
	x := openingNameEnv60(t)
	old := legacyOpening60(t, x)
	wireOpeningNameHTTP60(t, x)
	supplyMarker60(t, x, old)
	sent := submitOpeningName60(t, x, openingNameRow60("合成上级", "0007", "000099"))
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := nameTask28(t, x.checker, page.Items[0].ReviewId)
	checkOpeningRoster60(t, x, task, "DIFFERENT")
	rosterDecision60(t, x, task, 200)
	// 本人、原单及工作不变，只有核对标记不再有效。
	marker := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.PersonID(old.PersonID), hcmperidentifier.Kind("VERIFIED")).OnlyX(x.ctx)
	marker.Update().SetValidUntil(time.Now().UTC().Add(-time.Second)).ExecX(x.ctx)
	assertOpeningBlocked60(t, x, sent)
}

// assertOpeningBlocked60 拒绝整组且不建工作、不留下办理和写入结果。
func assertOpeningBlocked60(t *testing.T, x *formal0037, sent object) {
	t.Helper()
	before := residueRows60(x)
	reviewOpeningName60(t, x, sent, 409)
	require.Equal(t, before, residueRows60(x))
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}

// TestPER0060OpeningMakerExcluded 本人及同名候选经办不能占住该组待核原件。
func TestPER0060OpeningMakerExcluded(t *testing.T) {
	x, job := prepareMissing60(t, "PHONE")
	db, ctx := x.db.Client, x.ctx
	p := db.HcmPerPerson.GetX(ctx, job.PersonID)
	bind := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.maker.User.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	original := bind.PersonKey
	bind.Update().SetPersonKey(p.PersonKey).ExecX(ctx)
	// 同一经办代表两个情况，分别命中本人原号和同名候选。
	t.Run("本人", func(t *testing.T) { rejectSubmit60(t, x, missingRow60(), 403) })
	t.Run("候选", func(t *testing.T) { rejectSubmit60(t, x, openingNameRow60("合成上级", "0007", "000099"), 403) })
	// 还原有权的另一自然人，确认原号可由合格经办重新送核。
	bind.Update().SetPersonKey(original).ExecX(ctx)
	submitSupplement60(t, x, supplementFile60(t, missingRow60()))
}

// rejectSubmit60 正式送核拒绝后不得占号、建单、留下待核行。
func rejectSubmit60(t *testing.T, x *formal0037, row []string, status int) {
	t.Helper()
	q := openingRequest60("rule-HISTORY", supplementFile60(t, row))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	before := residueRows60(x)
	x.reader.call(t, openingPath60+"submit", q, status)
	require.Equal(t, before, residueRows60(x))
}

// TestPER0060OpeningEntryBusy 入职先发时不能送核，后识别同人也不得采用。
func TestPER0060OpeningEntryBusy(t *testing.T) {
	x := startFormal0037(t)
	d := x.register0037(t)
	require.Equal(t, "FILL", d.Stage)
	job := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	removeProfiles60(t, x, job.PersonID, "PHONE")
	// 先以不同主体送核，随后模拟另一家公司查实同一自然人。
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	d.Update().SetCompanyKey("co2").SetSubjectKey(x.supervisor).SetPersonID(job.PersonID).ExecX(x.ctx)
	t.Run("后识别", func(t *testing.T) { assertOpeningBlocked60(t, x, sent) })
	// 查清尚未执行后，由另一人按原组退回，入职原单不被追改。
	check := openingCheck60(sent)
	check["decision"], check["returnReason"] = "RETURN", "确认同一人已有未结入职单"
	require.Equal(t, "RETURNED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "FILL", x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).Stage)
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}

// TestPER0060OpeningEntryFirst 另一家公司填写或待查验均不得先送名单占用原号。
func TestPER0060OpeningEntryFirst(t *testing.T) {
	x := startFormal0037(t)
	d := x.register0037(t)
	job := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	removeProfiles60(t, x, job.PersonID, "PHONE")
	// 两种阶段共享同一原单，任一步拒绝后都应允许原入职继续。
	d.Update().SetCompanyKey("co2").SetSubjectKey(x.supervisor).SetPersonID(job.PersonID).ExecX(x.ctx)
	t.Run("填写", func(t *testing.T) { rejectSubmit60(t, x, missingRow60(), 409) })
	d.Update().SetStage("VERIFY").ExecX(x.ctx)
	t.Run("查验", func(t *testing.T) { rejectSubmit60(t, x, missingRow60(), 409) })
}

// assertOpeningShares60 新公司必须以自己的用途读取原卡，不能借用主账的授权。
func assertOpeningShares60(t *testing.T, x *formal0037) {
	t.Helper()
	job := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(x.ctx)
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	// 取卡必须带实际查看人和范围，写下查看记录后才交出。
	u := x.maker.User
	store := x.store
	store.Session = roles.Actor{TenantID: u.TenantID, UserID: u.UserID, MembershipID: u.MembershipID, Epoch: u.Epoch, BookID: u.BookID, Choice: u.Choice}
	binding := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(u.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyIDX(x.ctx)
	card, err := store.DailyCard(x.ctx, tx, data.DailyDocumentRead{Job: job, Binding: binding, Scope: strings.Repeat("a", 64)})
	require.NoError(t, err)
	require.NotEmpty(t, card)
	require.Equal(t, 1, tx.HcmPerViewLog.Query().Where(hcmperviewlog.FieldCode("CARD"), hcmperviewlog.Purpose("DETAIL"), hcmperviewlog.PersonID(job.PersonID)).CountX(x.ctx))
	// 原四项现值均有且只有一份对应本工作、本公司、本账套的用途。
	rows := tx.HcmPerRetention.Query().Where(hcmperretention.EmploymentID(job.ID), hcmperretention.ProfileIDNotNil(), hcmperretention.State("OPEN")).AllX(x.ctx)
	assertOpeningScopes60(t, x, job, rows)
}

// assertOpeningScopes60 核对现档引用和原密文主键，避免同名用途指错版本。
func assertOpeningScopes60(t *testing.T, x *formal0037, job *ent.HcmPerEmployment, rows []*ent.HcmPerRetention) {
	t.Helper()
	require.Len(t, rows, 4)
	scopes := map[string]*ent.HcmPerRetention{}
	for _, r := range rows {
		scopes[r.ScopeKey] = r
	}
	// 每个字段都使用本人的同一份现档。
	for _, field := range []string{"NAME", "PHONE", "ID", "CARD"} {
		r := scopes[fmt.Sprintf("profile:%d:%s", job.ID, field)]
		require.NotNil(t, r)
		p := field60(t, x, job.PersonID, field)
		require.Equal(t, p.profileID, ptrVal60(r.ProfileID))
		require.Equal(t, p.secretID, r.SecretID)
		require.Equal(t, job.OriginBookID, r.BookID)
		require.Equal(t, job.EmployerKey, ptrVal60(r.CompanyKey))
	}
}
