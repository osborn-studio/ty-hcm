// 启用名单无照片时仍按本单、整组及当前核对人核证。
package data

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// roster28 测试替身只提供核准来源和号码，实际旧档和留证从数据库回读。
type roster28 struct {
	failed bool           // 名单读取故障
	query  CandidateQuery // 本次名单行的查重条件
	deny   bool           // 当前授权是否被撤销
}

// Query 复用名单行的受控号码。
func (s *roster28) Query(context.Context, *ent.Tx, NameSourceInput) (CandidateQuery, error) {
	if s.failed {
		return CandidateQuery{}, roles.ErrConflict
	}
	return s.query, nil
}

// Candidates 复用本事务冻结组。
func (*roster28) Candidates(_ context.Context, _ *ent.Tx, in NameSourceInput, _ CandidateQuery) (perstore.CandidateSet, error) {
	return in.Command.Set, nil
}

// Originals 名单模板没有证件照片。
func (*roster28) Originals(context.Context, *ent.Tx, NameSourceInput, per.ViewRoute) ([]per.Original, error) {
	return nil, nil
}

// NameViewGrant 核准或拒绝当前登录。
func (s *roster28) NameViewGrant(_ context.Context, _ *ent.Tx, in NameSourceInput, v per.ViewRoute) (per.ViewGrant, error) {
	k := in.Command
	return per.ViewGrant{Route: v, Allowed: !s.deny, Member: k.Check.Grant.Member, Source: k.Check.Grant.Authority, Qualification: 1, Scope: k.Set.Basis, Group: k.Set.Digest()}, nil
}

// rosterDocket28 名单原单和旧档核准名册各有独立修订。
func rosterDocket28(ctx context.Context, c *ent.Client, k NameCommand) {
	s := k.Set
	create := func(rev int64, subject string) *ent.HcmPerDocketCreate {
		return c.HcmPerDocket.Create().SetTenantID(s.Tenant).SetBookID(s.Book).SetRevisionID(rev).SetCaseID(rev).SetRootCaseID(rev).SetKind("REVIEW").
			SetSubjectKey(subject).SetCompanyKey("company").SetOrgID(1).SetOwnerMember(7).SetOwnerBindingID(s.Binding).SetOwnerEpoch(1).SetMatchEpoch(s.Epoch).
			SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(s.Basis)
	}
	create(6, "subject").SetStage("REVIEW").SetForm([]byte("{}")).ExecX(ctx)
	rosterOpening28(ctx, c, k)
	// 登录详情核对的是本次密封名单，不能以候选本人的原件日志代替。
	c.HcmPerSecret.Create().SetID(77).SetTenantID(1).SetCaseID(7).SetUID("sheet").SetItem("TEMP").SetCommandID(1).SetCipher([]byte("sheet")).SetKeyVersion(1).SetDigest(s.Basis).ExecX(ctx)
	create(7, s.Subject).SetStage("REVIEW").SetForm([]byte(`{"Ref":{"id":"77","tenant":"1","uid":"sheet","item":"TEMP"}}`)).ExecX(ctx)
}

// rosterPacket28 由真实待核行建立本次授权路径。
func rosterPacket28(t *testing.T) (context.Context, *ent.Tx, NamePacket) {
	ctx, c := entryDB(t)
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	require.NoError(t, err)
	k := nameCommand(ctx, c)
	k.Set.Rows[0].Photo = "NEVER"
	k.Check.Set = k.Set.Digest()
	c.HcmPerReview.UpdateOneID(k.Review).SetPhotoState("NEVER").SetSetDigest(k.Check.Set).ExecX(ctx)
	rosterDocket28(ctx, c, k)
	profileEmployment(ctx, c, k.Check.Candidate, "UTC")
	// 证件标记来自原单账套，雇佣可以来自另一本账。
	c.HcmBook.Create().SetID(k.Set.Book).SetTenantID(k.Set.Tenant).SetCode("marker").SetName("证件原账").SetTimeZone("UTC").SetStatus("ENABLED").ExecX(ctx)
	// 旧档号码取人员标识。
	c.HcmPerIdentifier.Create().SetPersonID(k.Check.Candidate).SetTenantID(1).SetOriginBookID(5).SetRevisionID(6).SetKind("VERIFIED").
		SetNamespace("ID").SetValueKey(strings.Repeat("c", 64)).SetSourceKey("archive").SetProofRef("proof").SetValidFrom(time.Now().Add(-time.Hour)).ExecX(ctx)
	tx, err := c.Tx(context.WithoutCancel(ctx))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tx.Rollback()) })
	return ctx, tx, rosterAccess28(t, k)
}

// rosterAccess28 仅测试期间替换来源，恢复其他模块原有登记。
func rosterAccess28(t *testing.T, k NameCommand) NamePacket {
	src := &roster28{query: CandidateQuery{Tenant: 1, Name: "合成同名", Document: "ID", Marker: strings.Repeat("a", 64)}}
	replaceRoster28(t, src)
	v := per.ViewRoute{Tenant: 1, Book: 5, User: 9, Binding: 12, Case: 7, Revision: 7, OwnerEpoch: 1, Review: k.Review, Generation: 1, Pool: 2, Purpose: "NAME"}
	store := SecretRepo{Keys: &SecretKeys{tenant: 1}, Session: roles.Actor{UserID: 9, MembershipID: 11}}
	repo := ViewRepo{Store: store, Pool: func(context.Context, *ent.Tx, per.ViewGrant) error { return nil }}
	repo.Revision = func(ctx context.Context, tx *ent.Tx, r per.ViewRequest) (per.OriginalSet, error) {
		files, err := k.NameOriginalSet(ctx, tx, r.Route, store)
		return per.OriginalSet{Files: files}, err
	}
	repo.Authorize = func(ctx context.Context, tx *ent.Tx, r per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
		return src.NameViewGrant(ctx, tx, NameSourceInput{Command: k}, r)
	}
	return NamePacket{Repo: repo, Route: v, Command: k, Query: src.query}
}

// replaceRoster28 在同一锁下替换和恢复已注册的名单来源。
func replaceRoster28(t *testing.T, src *roster28) {
	nameSourceMu.Lock()
	old := nameSources["REVIEW"]
	nameSources["REVIEW"] = src
	nameSourceMu.Unlock()
	t.Cleanup(func() {
		nameSourceMu.Lock()
		defer nameSourceMu.Unlock()
		if old == nil {
			delete(nameSources, "REVIEW")
		} else {
			nameSources["REVIEW"] = old
		}
	})
}

// TestPER0028RosterProof 双方标记真实比对，只有一方的标记时两种结论都不得核准。
func TestPER0028RosterProof(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	g := NamePhotoGroup{Set: p.Command.Set, Query: p.Query, At: p.Command.At}
	proof, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.NoError(t, err)
	require.True(t, proof.Marker && proof.Register && proof.History && proof.MissingProof)
	require.False(t, proof.MarkerMatch)
	g.Query.Marker = strings.Repeat("c", 64)
	same, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.NoError(t, err)
	require.True(t, same.Marker && same.MarkerMatch)
	// 单方缺失时不能以标识存在替代核对结果。
	g.Query.Marker = ""
	missing, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.NoError(t, err)
	require.False(t, missing.Marker)
	requireSupplement28(t, p, missing)
}

// requireSupplement28 其余依据齐全时，缺一方标记仍不能作出任何结论。
func requireSupplement28(t *testing.T, p NamePacket, proof NamePhotoProof) {
	k := p.Command.Check
	k.MissingProof, k.Marker, k.Register, k.History = proof.MissingProof, proof.Marker, proof.Register, proof.History
	for _, verdict := range []string{"SAME", "DIFFERENT"} {
		k.Verdict = verdict
		require.Equal(t, "SUPPLEMENT", p.Command.Set.Check(k))
	}
}

// TestPER0028RosterOpen 无件也要先打开本组资料，再由原核对人在本代写结论。
func TestPER0028RosterOpen(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	_, err := p.Stamp(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
	detail, err := p.OpenDetail(ctx, tx)
	files := detail.Files
	require.NoError(t, err)
	require.Empty(t, files)
	row := tx.HcmPerViewLog.Query().OnlyX(ctx)
	require.Nil(t, row.AssetID)
	require.Equal(t, "OPENED", row.Phase)
	// 改变号码依据后，旧打开记录不可沿用。
	tx.HcmPerIdentifier.Update().AddVersion(1).ExecX(ctx)
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
	_, err = p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	decideRoster28(t, ctx, tx, p)
}

// decideRoster28 在同一事务完成留证、验签和抢占。
func decideRoster28(t *testing.T, ctx context.Context, tx *ent.Tx, p NamePacket) {
	e, err := p.expected(ctx, tx)
	require.NoError(t, err)
	p.Command.Check = e.Check
	id, err := p.Stamp(ctx, tx)
	require.NoError(t, err)
	checkRosterTrace28(t, tx.HcmPerEvidence.GetX(ctx, id).Basis)
	p.Command.Check.Proof = id
	require.NoError(t, p.Command.CanViewName())
	p.Command.ProofFor = p.ProofFor
	require.NoError(t, RecordName(ctx, tx, p.Command))
	row := tx.HcmPerReview.GetX(ctx, p.Command.Review)
	require.Equal(t, "DIFFERENT", *row.Verdict)
	require.Equal(t, "PASSED", row.State)
}

// TestPER0028RosterDenied 无权、状态待查、旧档或本人有件时均不能按缺图记打开。
func TestPER0028RosterDenied(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	// 资料在但来源无权，适配器即使交付空清单也必须拒绝。
	secret := profileSecret(ctx, tx.Client(), ProfileAdoption{Tenant: 1, Person: p.Command.Check.Candidate, Field: "ASSET", Command: 1})
	_, err := p.OpenDetail(ctx, tx)
	require.Error(t, err)
	tx.HcmPerSecret.UpdateOneID(secret).SetEraseState("SEALED").AddEraseEpoch(1).ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
	tx.HcmPerSecret.UpdateOneID(secret).ClearPersonID().SetCaseID(p.Route.Case).SetEraseState("OPEN").ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
}

// TestPER0028RosterPurge 仅完成清除且留有凭据的原件可作为缺件。
func TestPER0028RosterPurge(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	g := NamePhotoGroup{Set: p.Command.Set, Query: p.Query, At: p.Command.At}
	g.Set.Rows[0].Photo = "PURGED"
	secret := profileSecret(ctx, tx.Client(), ProfileAdoption{Tenant: 1, Person: p.Command.Check.Candidate, Field: "ASSET", Command: 1})
	tx.HcmPerSecret.UpdateOneID(secret).SetEraseState("PURGED").AddEraseEpoch(1).ExecX(ctx)
	_, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.Error(t, err)
	tx.HcmPerSecret.UpdateOneID(secret).SetPurgedAt(time.Now()).ClearCipher().ExecX(ctx)
	proof, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.NoError(t, err)
	require.True(t, proof.MissingProof)
}

// TestPER0028EntryMissing 入职单本人没有新证时不允许借名单例外通过。
func TestPER0028EntryMissing(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	tx.HcmPerDocket.UpdateOneID(tx.HcmPerDocket.Query().Where(docket.RevisionID(7)).OnlyIDX(ctx)).SetKind("ENTRY").ExecX(ctx)
	_, err := p.OpenDetail(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
}

// TestPER0028RosterRevoked 首次打开后撤权、失去池行或名单读取失败，不能沿用凭据。
func TestPER0028RosterRevoked(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	_, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	src, _, err := NameSourceForReview(ctx, tx.Client(), tx.HcmPerReview.GetX(ctx, p.Command.Review))
	require.NoError(t, err)
	current := src.(*roster28)
	current.deny = true
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
	current.deny = false
	// 实际来源重读失败不可视作从未收取。
	current.failed = true
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
	current.failed = false
	p.Repo.Pool = func(context.Context, *ent.Tx, per.ViewGrant) error { return roles.ErrForbidden }
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
}

// TestPER0028RosterResidual 清除日期与仍有密文互相矛盾时必须停在待查。
func TestPER0028RosterResidual(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	g := NamePhotoGroup{Set: p.Command.Set, Query: p.Query, At: p.Command.At}
	g.Set.Rows[0].Photo = "PURGED"
	secret := profileSecret(ctx, tx.Client(), ProfileAdoption{Tenant: 1, Person: p.Command.Check.Candidate, Field: "ASSET", Command: 1})
	tx.HcmPerSecret.UpdateOneID(secret).SetEraseState("PURGED").SetPurgedAt(time.Now()).AddEraseEpoch(1).ExecX(ctx)
	_, err := NamePhotoProofFor(ctx, tx, g, p.Command.Check.Candidate)
	require.Error(t, err)
}

// TestPER0028RosterDetail 纯取件不能代写打开，详情只提供核准资料且内容变化作废。
func TestPER0028RosterDetail(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	_, err := p.Originals(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
	detail, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	require.NotNil(t, detail.Roster)
	require.Equal(t, "REVIEW", detail.Roster.Source)
	require.Equal(t, "DIFFERENT", detail.Roster.Comparison)
	require.Len(t, detail.Roster.History, 1)
	require.Equal(t, "UTC", detail.Roster.History[0].EmploymentNo)
	require.NoError(t, p.RequireViewed(ctx, tx, p.Route))
	// 同一代的来源名单更新后须重新打开。
	tx.HcmPerSecret.UpdateOneID(77).AddVersion(1).ExecX(ctx)
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
}

// TestPER0028SourcePhotos 启用名单适配器与入职共用同一旧档照片判定。
func TestPER0028SourcePhotos(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	rows := p.Command.Set.Rows
	rows[0].Photo = "AVAILABLE"
	require.NoError(t, MarkNamePhotos(ctx, tx, tx.HcmPerDocket.Query().Where(docket.RevisionID(7)).OnlyX(ctx), rows))
	require.Equal(t, "NEVER", rows[0].Photo)
}

// checkRosterTrace28 证明按来源和版本追到各项依据，不能复制证件标记或工号值。
func checkRosterTrace28(t *testing.T, raw []byte) {
	var seal nameSeal
	require.NoError(t, json.Unmarshal(raw, &seal))
	require.NotNil(t, seal.Roster)
	require.NotNil(t, seal.Roster.Proof.Opening)
	a := seal.Roster.Proof.Archive
	require.Equal(t, "DIFFERENT", a.Comparison)
	require.Positive(t, a.Revision)
	require.Len(t, a.Identifiers, 1)
	require.Len(t, a.Jobs, 1)
	require.NotContains(t, string(raw), strings.Repeat("c", 64))
	require.NotContains(t, string(raw), "UTC")
}

// TestPER0028RosterChain 缺少执行或错用来源账套时不能用原单阶段替代办成链。
func TestPER0028RosterChain(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	tx.HcmPerDocket.Update().Where(docket.RevisionID(6)).SetStage("APPLIED").ExecX(ctx)
	tx.HcmExecution.Update().SetState("READY").ExecX(ctx)
	_, err := p.OpenDetail(ctx, tx)
	require.Error(t, err)
	tx.HcmExecution.Update().SetState("APPLIED").ExecX(ctx)
	tx.HcmPerImportLine.Update().SetSourceBookID(9).ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
}

// TestPER0028RosterCase 执行只认本企业、本账、本案的对象键，组键和其他案均不可替代。
func TestPER0028RosterCase(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	tx.HcmExecution.Update().SetEffectKey("opening").ExecX(ctx)
	_, err := p.OpenDetail(ctx, tx)
	require.Error(t, err)
	tx.HcmExecution.Update().SetEffectKey("opening-case").ExecX(ctx)
	tx.HcmCase.UpdateOneID(6).SetTenantID(2).ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
	// 账套不符也不能用同一对象键证明生效。
	tx.HcmCase.UpdateOneID(6).SetTenantID(1).SetBookID(7).ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
	require.Zero(t, tx.HcmPerViewLog.Query().CountX(ctx))
}

// TestPER0028ArchiveWorkScope 未获权的历史工作不进入响应、判据或打开摘要，获权后才按期间展示。
func TestPER0028ArchiveWorkScope(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	id := p.Command.Check.Candidate
	old := profileEmployment(ctx, tx.Client(), id, "Asia/Shanghai")
	tx.HcmPerEmployment.UpdateOne(old).SetValidUntil(old.ValidFrom.AddDate(0, 1, 0)).ExecX(ctx)
	d, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	require.Len(t, d.Roster.History, 1)
	require.Equal(t, "UTC", d.Roster.History[0].EmploymentNo)
	tx.HcmPerEmployment.UpdateOne(old).AddVersion(1).ExecX(ctx)
	require.NoError(t, p.RequireViewed(ctx, tx, p.Route))
	// 只有获权的历史工作时，按该工作实际期间核证。
	g := NamePhotoGroup{Set: p.Command.Set, Query: p.Query, At: p.Command.At}
	g.Set.Rows[0].Works = []int64{old.ID}
	proof, err := NamePhotoProofFor(ctx, tx, g, id)
	require.NoError(t, err)
	require.Equal(t, []nameFact{{old.ID, old.Version + 1}}, proof.Archive.Jobs)
	require.Equal(t, "2026-02-01", proof.history[0].ValidUntil)
}

// TestPER0028ArchivePeer 同案另一任务独立副本不属于名单本人，错挂或来源不明仍拒绝。
func TestPER0028ArchivePeer(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	db := tx.Client()
	peer := profilePerson(ctx, db, "other", nil)
	s := p.Command.Set
	r := db.HcmPerReview.Create().SetTenantID(1).SetBookID(5).SetRevisionID(7).SetKind("NAME").SetObjectKey("peer").
		SetGeneration(1).SetMatchEpoch(s.Epoch).SetCandidateID(peer.ID).SetSetDigest(s.Digest()).SetPhotoState("AVAILABLE").
		SetState("PENDING").SetBasisDigest(s.Basis).SetCommandID(1).SetMemberID(7).SetBindingID(8).SetActorKey("maker").SaveX(ctx)
	v := db.HcmPerSecret.Create().SetTenantID(1).SetCaseID(7).SetPersonID(peer.ID).SetUID("peer").SetItem("ASSET").SetCommandID(1).SetCipher([]byte("photo")).SetKeyVersion(1).SetDigest(s.Basis).SaveX(ctx)
	u := db.HcmPerRetention.Create().SetTenantID(1).SetBookID(5).SetCaseID(7).SetSecretID(v.ID).SetScopeKey(nameCopyScope(r.ID, 1, 0)).SetSubjectKey(peer.PersonKey).SetCompanyKey("company").SetFromAt(time.Now()).SetState("OPEN").SaveX(ctx)
	_, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	// 用途不再匹配时不能按他人件忽略。
	db.HcmPerRetention.UpdateOne(u).SetScopeKey("orphan").ExecX(ctx)
	_, err = p.OpenDetail(ctx, tx)
	require.Error(t, err)
}

// TestPER0028ArchiveReason 无图时分别返回两方有据的照片状态，不以文件数量代替。
func TestPER0028ArchiveReason(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	d, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	raw, err := json.Marshal(d.Roster)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"SubjectPhotoState":"NEVER"`)
	require.Contains(t, string(raw), `"CandidatePhotoState":"NEVER"`)
}

// TestPER0028HistoricalGrant 无现职时只认已核历史段，不能凭空工作集或其他工作领用。
func TestPER0028HistoricalGrant(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	job := tx.HcmPerEmployment.Query().OnlyX(ctx)
	tx.HcmPerEmployment.UpdateOne(job).SetValidUntil(job.ValidFrom.AddDate(0, 2, 0)).ExecX(ctx)
	k := p.Command
	k.Set.Rows[0].Works = nil
	k.Check.Set = k.Set.Digest()
	tx.HcmPerReview.UpdateOneID(k.Review).SetSetDigest(k.Check.Set).ExecX(ctx)
	require.Error(t, k.CanViewName())
	// 授权仅有中间十天，显示、打开及签署依据均不得包含边界之外的期间。
	k.Set.Rows[0].History = []perstore.NamePeriod{{Work: job.ID, Segment: 7, Version: 1, From: "2026-01-15", Until: "2026-01-25"}}
	k.Check.Grant.Works = k.Set.Rows[0].CheckWorks()
	p = rosterAccess28(t, k)
	d, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	require.Equal(t, []NameEmployment{{EmploymentNo: "UTC", ValidFrom: "2026-01-15", ValidUntil: "2026-01-25"}}, d.Roster.History)
	require.NoError(t, p.RequireViewed(ctx, tx, p.Route))
	p.Command.Set.Rows[0].History[0].From = "2026-01-17"
	require.Error(t, p.RequireViewed(ctx, tx, p.Route))
}

// TestPER0028ArchivePurgedReason 同一详情分别出示未收与有终态证据的已清除。
func TestPER0028ArchivePurgedReason(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	k := p.Command
	id := profileSecret(ctx, tx.Client(), ProfileAdoption{Tenant: 1, Person: k.Check.Candidate, Field: "ASSET", Command: 1})
	tx.HcmPerSecret.UpdateOneID(id).SetEraseState("PURGED").AddEraseEpoch(1).SetPurgedAt(time.Now()).ClearCipher().ExecX(ctx)
	k.Set.Rows[0].Photo = "PURGED"
	k.Check.Set = k.Set.Digest()
	tx.HcmPerReview.UpdateOneID(k.Review).SetSetDigest(k.Check.Set).SetPhotoState("PURGED").ExecX(ctx)
	d, err := rosterAccess28(t, k).OpenDetail(ctx, tx)
	require.NoError(t, err)
	require.Equal(t, "NEVER", d.Roster.SubjectPhotoState)
	require.Equal(t, "PURGED", d.Roster.CandidatePhotoState)
}

// archiveDay28 分别断言两个来源账套的有效事实。
type archiveDay28 struct {
	hours   int // 相对上海零点的小时数。
	markers int // 已生效证件数。
	jobs    int // 已生效雇佣数。
}

// TestPER0028ArchiveLocalDay 同一时刻按证件和工作各自原账套的日界核对，失效日不含。
func TestPER0028ArchiveLocalDay(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tx.HcmBook.UpdateOneID(p.Command.Set.Book).SetTimeZone("Asia/Shanghai").ExecX(ctx)
	tx.HcmPerIdentifier.Update().SetValidFrom(start).SetValidUntil(start.AddDate(0, 0, 1)).ExecX(ctx)
	// 上海一日零点，UTC 仍是前日。工作从 UTC 一日零点起才可查。
	call := OpeningNameCall{Context: ctx, Tx: tx, At: start.Add(-8 * time.Hour)}
	for _, step := range []archiveDay28{{-1, 0, 0}, {0, 1, 0}, {8, 1, 1}, {24, 0, 1}} {
		current := call
		current.At = call.At.Add(time.Duration(step.hours) * time.Hour)
		b, err := current.archiveBatch(p.Query, []int64{p.Command.Check.Candidate}, p.Command.Set.Rows[0].Works)
		require.NoError(t, err)
		require.Len(t, b.markers, step.markers)
		require.Len(t, b.jobs, step.jobs)
	}
}
