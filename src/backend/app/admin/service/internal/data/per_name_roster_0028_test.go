// 启用名单无照片时仍按本单、整组及当前核对人核证。
package data

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// roster28 测试替身只提供核准来源和号码，实际旧档和留证从数据库回读。
type roster28 struct {
	query CandidateQuery // 本次名单行的查重条件
	deny  bool           // 当前授权是否被撤销
}

// Query 复用名单行的受控号码。
func (s *roster28) Query(context.Context, *ent.Tx, NameSourceInput) (CandidateQuery, error) {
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
	create(6, "subject").SetPersonID(k.Check.Candidate).SetStage("APPLIED").SetForm([]byte("{}")).ExecX(ctx)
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
	g := NamePhotoGroup{Set: p.Command.Set, Query: p.Query}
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
