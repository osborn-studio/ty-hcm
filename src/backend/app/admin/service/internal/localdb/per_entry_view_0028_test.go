// 同一原单的本人新证和同名候选件分别经 0020、0021 真实仓储办理。
package localdb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// originals28 真实新证完成归单，随后建立待核查人和原单池。
func (f *entryGuard) originals28(t *testing.T) (directory.NameReview, data.SecretRepo, []byte) {
	t.Helper()
	m := f.materials25(t)
	values := map[string]string{"name": f.draft.Registration.Name, "identity.kind": "CN_ID", "identity.number": "SYNTHETIC28"}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }))
	m.Write.Target.Version++
	m.Command = f.selfMaterialCommand25("entry-photo", m.Write)
	plan, raw := f.upload25(t, m, "ID_BOTH")
	_, err := m.Attach(f.ctx, plan, "ID_BOTH")
	require.NoError(t, err)
	// 姓名资料和申请人证件由锁内真实标记重建。
	q, _ := f.nameReview(t)
	m.Store.Session = q.Operator.Actor
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		q.Query, err = m.Store.EntryCandidate(f.ctx, tx, tx.HcmPerDocket.Query().OnlyX(f.ctx))
		return err
	}))
	return q, m.Store, raw
}

// copy28 用单人、单用途的合成副本代表已归属到本单的旧档，绑定实际核查任务。
func (f entryGuard) copy28(t *testing.T, s data.SecretRepo, q directory.NameReview, raw []byte) int64 {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	k := q.Command.Check
	cmd := f.command("copy", k.Grant.Actor)
	p := data.UploadPlan{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Member: k.Grant.Member, Binding: k.Bound, Actor: k.Grant.Actor, Command: cmd,
		Target: fmt.Sprint("name/", q.Command.Review), Category: "ID_BOTH", Sequence: 1, Edition: 1, Extension: "png", Size: int64(len(raw)), Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
	// 测试授权只适用于这一份确定的单人归单计划。
	u := data.UploadRepo{Store: s, Guard: func(_ context.Context, _ *ent.Tx, v data.UploadPlan) error {
		if v != p {
			return roles.ErrForbidden
		}
		return nil
	}}
	_, err := u.Begin(f.ctx, p)
	require.NoError(t, err)
	_, err = u.Receive(f.ctx, data.UploadPart{Plan: p, Ordinal: 1, Digest: p.Digest, Size: p.Size, Content: bytes.NewReader(raw)})
	require.NoError(t, err)
	// 与新证内容相同但人员、密文、用途及原件编号完全独立。
	use := data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Person: k.Candidate, Command: cmd, Subject: "subject", Company: d.CompanyKey, Scope: p.Target}
	item, err := u.Attach(f.ctx, p, data.Adoption{Use: use, Bind: func(context.Context, *ent.Tx, data.UploadedAsset) error { return nil }})
	require.NoError(t, err)
	return item.ID
}

// nameAccess28 模拟已核准的实时目录，实际原单、办理履历、核查池及原件依赖仍全部从库中读取。
func (f entryGuard) nameAccess28(q directory.NameReview, s data.SecretRepo) directory.NameOriginals {
	a := directory.NameOriginals{Review: q, Store: s}
	a.Authorize = func(_ context.Context, _ *ent.Tx, r per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
		v := q.Command
		return per.ViewGrant{Route: r, Member: v.Check.Grant.Member, Source: q.Source.Key, Qualification: 1, Scope: v.Set.Basis, Allowed: true, Group: v.Set.Digest()}, nil
	}
	return a
}

// view28 只有完整返回且展示才可签发本候选核查证据，不能换成审批用途。
func (f entryGuard) view28(t *testing.T, a directory.NameOriginals, id int64) {
	t.Helper()
	r := a.Repo()
	q, err := a.Request(f.ctx, id)
	require.NoError(t, err)
	delivery, err := r.Start(f.ctx, q)
	require.NoError(t, err)
	clear(delivery.Bytes)
	k := delivery.Ticket
	require.Error(t, r.NameShown(f.ctx, k))
	require.NoError(t, r.Returned(f.ctx, k))
	require.Error(t, r.Shown(f.ctx, k))
	// 审批的同意守卫也不能使用同名核查看过的单件。
	require.Error(t, f.write(func(tx *ent.Tx) error { return r.RequireViewed(f.ctx, tx, q.Route) }))
	require.NoError(t, r.NameShown(f.ctx, k))
	require.Error(t, r.NameShown(f.ctx, k))
}

// TestPER0028ViewedProof 同修订、同核对人、同原件内容也不能借用别的候选和意见。
func TestPER0028ViewedProof(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	a := f.nameAccess28(q, s)
	bound := a.Bind()
	run := func(tx *ent.Tx) error { return bound.Record(f.ctx, tx) }
	require.Error(t, f.write(run))
	f.view28(t, a, id)
	require.Error(t, f.write(func(tx *ent.Tx) error { _, err := a.Stamp(f.ctx, tx); return err }))
	// 候选原件不能代替本人新证，二者都看完也不能冒用同一核对人的空白证据。
	set, err := data.DocketOriginals(f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx))
	require.NoError(t, err)
	f.view28(t, a, set.Files[0].ID)
	require.Error(t, f.write(run))
	f.verify28(t, a, &bound)
	require.NoError(t, f.write(run))
	require.Error(t, f.write(run))
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	verifyEntryGuard(t, f.db)
}

// verify28 利用真正的证据回调逐项破坏候选、版本、组代及意见。
func (f entryGuard) verify28(t *testing.T, a directory.NameOriginals, q *directory.NameReview) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		id, err := a.Stamp(f.ctx, tx)
		q.Command.Check.Proof = id
		return err
	}))
	check := q.Command.ProofFor
	changes := []func(*data.NameEvidence){
		func(v *data.NameEvidence) { v.Candidate++ }, func(v *data.NameEvidence) { v.Version++ }, func(v *data.NameEvidence) { v.Review++ },
		func(v *data.NameEvidence) { v.Epoch++ }, func(v *data.NameEvidence) { v.Generation++ }, func(v *data.NameEvidence) { v.Digest = v.Digest[1:] },
		func(v *data.NameEvidence) { v.Check.Verdict = "SAME" }, func(v *data.NameEvidence) { v.Check.Reason++ },
	}
	// 每次失败保留原池，不能影响合法核对的提交。
	for _, change := range changes {
		q.Command.ProofFor = func(ctx context.Context, tx *ent.Tx, v data.NameEvidence) error { change(&v); return check(ctx, tx, v) }
		require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Record(f.ctx, tx) }), roles.ErrConflict)
	}
	q.Command.ProofFor = check
}

// TestPER0028AtomicName 核实事务单独核权，证据写成后结论失败时一并回滚。
func TestPER0028AtomicName(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	a := f.nameAccess28(q, s)
	f.view28(t, a, id)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	set, err := data.DocketOriginals(d)
	require.NoError(t, err)
	f.view28(t, a, set.Files[0].ID)
	// 旧授准、已撤来源、错候选或缺少实际授权服务均不得复用展示。
	f.denyOriginals28(t, a, id)
	a.Review.Command.Check.Proof = 0
	a.Review.Command.Check.Verdict = "INVALID"
	f.finishName28(t, a)
}

// denyOriginals28 通过真实 0021 授准重验当前原单、组代与本人新证用途。
func (f entryGuard) denyOriginals28(t *testing.T, a directory.NameOriginals, id int64) {
	t.Helper()
	req, err := a.Request(f.ctx, id)
	require.NoError(t, err)
	for _, change := range []func(*directory.NameOriginals){
		func(v *directory.NameOriginals) { v.Review.Command.Check.Candidate++ },
		func(v *directory.NameOriginals) { v.Review.Command.Generation++ },
		func(v *directory.NameOriginals) { v.Review.Source.Version++ },
		func(v *directory.NameOriginals) { v.Authorize = nil },
		func(v *directory.NameOriginals) { v.Review.Query.Marker = v.Review.Command.Set.Basis },
	} {
		// 仍使用原页的请求，避免从变更后的错误条件重新生成有效请求。
		alt := a
		change(&alt)
		_, err := alt.Repo().Start(f.ctx, req)
		require.Error(t, err)
	}
}

// finishName28 结论失败时查证据数和池状态，成功后检查唯一指向。
func (f entryGuard) finishName28(t *testing.T, a directory.NameOriginals) {
	t.Helper()
	db, ctx := f.db.Client, f.ctx
	count := db.HcmPerEvidence.Query().CountX(ctx)
	run := func(tx *ent.Tx) error { return a.Record(ctx, tx) }
	require.Error(t, f.write(run))
	require.Equal(t, count, db.HcmPerEvidence.Query().CountX(ctx))
	require.Nil(t, db.HcmPerTaskPool.GetX(ctx, a.Review.Source.Pool).ClosedAt)
	// 二次采用同一合法展示，保留成功的唯一一份核查依据。
	a.Review.Command.Check.Verdict = "DIFFERENT"
	require.NoError(t, f.write(run))
	require.Equal(t, count+1, db.HcmPerEvidence.Query().CountX(ctx))
	row := db.HcmPerReview.GetX(ctx, a.Review.Command.Review)
	require.Equal(t, "PASSED", row.State)
	require.NotNil(t, row.ProofID)
	require.Equal(t, a.Review.Command.Command, db.HcmPerEvidence.GetX(ctx, *row.ProofID).CommandID)
	verifyEntryGuard(t, f.db)
}
