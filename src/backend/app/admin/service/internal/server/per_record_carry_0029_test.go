// 正式合并后原卡的份额和保留期仍按原件逐项核验。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
)

// pairCardUse29 只读工作采用，不把开户登记等其他用途算作当前工作。
func pairCardUse29(x *formal0037, c *ent.HcmPerProfile) *ent.HcmPerRetention {
	return x.db.Client.HcmPerRetention.Query().Where(r.ProfileID(c.ID), r.SecretID(*c.SecretID), r.EmploymentIDNotNil(), r.State("OPEN")).OnlyX(x.ctx)
}

// sameUse29 不能借合并、拆分变更原录入与用途的归属和到期时刻。
func sameUse29(t *testing.T, old, now *ent.HcmPerRetention) {
	t.Helper()
	require.Equal(t, old.ID, now.ID)
	require.Equal(t, old.Version+1, now.Version)
	require.Equal(t, old.SecretID, now.SecretID)
	require.NotEqual(t, *old.ProfileID, *now.ProfileID)
	require.Equal(t, old.CompanyKey, now.CompanyKey)
	require.Equal(t, old.BookID, now.BookID)
	require.Equal(t, old.EmploymentID, now.EmploymentID)
	require.Equal(t, old.ScopeKey, now.ScopeKey)
	require.Equal(t, old.FromAt, now.FromAt)
	require.Equal(t, old.DueAt, now.DueAt)
	require.Equal(t, old.UseUntil, now.UseUntil)
}

// TestPER0029FormalExpiredCarry 一份原卡转引后到期，按原件只清一次，撤销合并不能复活任何一侧。
func TestPER0029FormalExpiredCarry(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b, q := singlePair29(t, x)
	orig := activePair29(x, a.ID, "CARD")
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	linked := activePair29(x, b.ID, "CARD")
	require.Equal(t, *orig.SecretID, *linked.SecretID)
	expirePair29(t, x, *orig.SecretID)
	// 已清工作份额继续关闭，撤销只结束转入版。
	db := x.db.Client
	require.Zero(t, db.HcmPerRetention.Query().Where(r.SecretID(*orig.SecretID), r.State("OPEN")).CountX(x.ctx))
	split := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成到期拆回", "requestId": rand.Text(), "mergeRevisionId": merged["revisionId"]}
	require.Equal(t, "APPLIED", pairApply29(t, x, split)["execution"])
	require.Zero(t, db.HcmPerProfile.Query().Where(p.PersonIDIn(a.ID, b.ID), p.FieldCode("CARD"), p.ActiveUntilIsNil()).CountX(x.ctx))
	require.Zero(t, db.HcmPerRetention.Query().Where(r.SecretID(*orig.SecretID), r.State("OPEN")).CountX(x.ctx))
	// Ent 的可空字节列可能被扫描为指向空切片的指针，直接查库核实两种载体均已清空。
	require.True(t, db.HcmPerSecret.Query().Where(s.ID(*orig.SecretID), s.EraseState("PURGED"), s.PurgedAtNotNil(), s.CipherIsNil(), s.ObjectKeyIsNil()).ExistX(x.ctx))
}

// transferAudit29 两种归属不同，复用本次核看人的真实绑定，只检验数据库的逐件查阅归属。
func transferAudit29(t *testing.T, x *formal0037, orig, linked *ent.HcmPerProfile) {
	t.Helper()
	ctx, db := x.ctx, x.db.Client
	grant := db.HcmPerViewLog.Query().Where(v.RevisionID(*linked.RevisionID), v.Phase("GRANTED")).FirstX(ctx)
	write := func(person int64) error {
		tx, err := db.Tx(ctx)
		require.NoError(t, err)
		defer func() { require.NoError(t, tx.Rollback()) }()
		return tx.HcmPerViewLog.Create().SetTenantID(grant.TenantID).SetBookID(grant.BookID).SetUserID(grant.UserID).
			SetBindingID(grant.BindingID).SetPurpose("DETAIL").SetFieldCode("CARD").SetSecretID(*linked.SecretID).SetPersonID(person).
			SetTraceKey(grant.TraceKey).SetScopeDigest(grant.ScopeDigest).SetReadKey(rand.Text()).SetPhase("GRANTED").Exec(ctx)
	}
	// 不能把密文或逐件审计改挂保留档案。
	require.NoError(t, write(orig.PersonID))
	require.ErrorContains(t, write(linked.PersonID), "PER_PROFILE_OWNER")
	err := db.HcmPerSecret.UpdateOneID(*orig.SecretID).SetPersonID(linked.PersonID).Exec(ctx)
	require.ErrorContains(t, err, "PER_SECRET_OWNER")
}

// TestPER0029FormalDifferentCard 两份有效整卡不同，不能借归属合并替代换卡。
func TestPER0029FormalDifferentCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Card: "000087654321"})
	pairOffice29(t, x)
	db, ctx := x.db.Client, x.ctx
	first, second := db.HcmPerPerson.GetX(ctx, a.PersonID), db.HcmPerPerson.GetX(ctx, b.PersonID)
	q := object{"kind": "MERGE", "fromNumber": first.PersonNo, "toNumber": second.PersonNo, "objectId": "a", "reason": "合成不同整卡", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	// 原单保留为草稿，未生成其他交接或归属。
	x.reader.call(t, pairPath29+"inspect", object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}, 409)
	require.Nil(t, db.HcmPerPerson.GetX(ctx, first.ID).CanonicalID)
	require.Zero(t, db.HcmPerResolution.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerProfile.Query().Where(p.PersonIDIn(first.ID, second.ID), p.ActiveUntilIsNil(), p.FieldCode("CARD")).CountX(ctx))
}

// TestPER0029FormalKeeperCard 仅保留人仍在用卡时不得变更版本或工作用途。
func TestPER0029FormalKeeperCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	expirePair29(t, x, *activePair29(x, a.ID, "CARD").SecretID)
	before := activePair29(x, b.ID, "CARD")
	usage := pairCardUse29(x, before)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成保留整卡", "requestId": rand.Text()}
	require.Equal(t, "APPLIED", pairChoice29("FROM").apply(t, x, q)["execution"])
	// 保留方的密文和引用都不改变。
	current := activePair29(x, b.ID, "CARD")
	require.Equal(t, before.ID, current.ID)
	require.Equal(t, before.Version, current.Version)
	require.Equal(t, usage.Version, pairCardUse29(x, current).Version)
}

// TestPER0029FormalNoCard 双方卡均已清除，不补卡也不恢复用途。
func TestPER0029FormalNoCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b, q := singlePair29(t, x)
	first, second := activePair29(x, a.ID, "CARD"), activePair29(x, b.ID, "CARD")
	expirePair29(t, x, *first.SecretID)
	n := x.db.Client.HcmPerProfile.Query().Where(p.FieldCode("CARD")).CountX(x.ctx)
	require.Equal(t, "APPLIED", pairApply29(t, x, q)["execution"])
	require.Equal(t, n, x.db.Client.HcmPerProfile.Query().Where(p.FieldCode("CARD")).CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmPerRetention.Query().Where(r.SecretIDIn(*first.SecretID, *second.SecretID), r.State("OPEN")).CountX(x.ctx))
}
