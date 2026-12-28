// 退回、撤回后照片、核验和候选必须以同一新稿为准。
package localdb

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0025RevisedOriginals 真实合件及密文随修订换版，新版能查重，旧识别依据不能当作新版。
func TestPER0025RevisedOriginals(t *testing.T) {
	f := issuedGuard(t)
	m := f.materials25(t)
	values := map[string]string{"name": "合成甲", "identity.kind": "CN_ID", "identity.number": "SYNTHETIC012345"}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }))
	m.Write.Target.Version++
	m.Command = f.selfMaterialCommand25("revision-photo", m.Write)
	p, _ := f.upload25(t, m, "ID_BOTH")
	x, err := m.Attach(f.ctx, p, p.Category)
	require.NoError(t, err)
	// 正式合件已提交。只在本次事务检查修订和用途，退出后清除这份试验后继。
	tx, err := f.db.Client.Tx(f.ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Query().ForUpdate().OnlyX(f.ctx)
	next := f.newRevision25(tx, d)
	f.carry25(t, tx, d, next)
	f.verifyCarry25(t, tx, m, x.ID)
}

// newRevision25 后继必须在同一原单下且明确指向原版。
func (f entryGuard) newRevision25(tx *ent.Tx, d *ent.HcmPerDocket) *ent.HcmRevision {
	r := tx.HcmRevision.GetX(f.ctx, d.RevisionID)
	return tx.HcmRevision.Create().SetCaseID(d.CaseID).SetBookID(d.BookID).SetTenantID(d.TenantID).
		SetPreviousID(r.ID).SetRevisionNo(r.RevisionNo + 1).SetOwnerMemberID(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).
		SetSubjectKey(*r.SubjectKey).SetFormKey(r.FormKey).SetFormVersion("1").SetPayload(r.Payload).SetApprovalState("DRAFT").SaveX(f.ctx)
}

// carry25 调用与审批退回相同的锁内换版流程，原识别请求与新版不再相同。
func (f entryGuard) carry25(t *testing.T, tx *ent.Tx, d *ent.HcmPerDocket, next *ent.HcmRevision) {
	t.Helper()
	prior, err := data.CurrentPhoto(d, per.IDName, "", "synthetic")
	require.NoError(t, err)
	raw, err := data.RevisedEntryForm(f.ctx, tx, d, next)
	require.NoError(t, err)
	now := tx.HcmPerDocket.UpdateOne(d).SetForm(raw).SetRevisionID(next.ID).AddVersion(1).SaveX(f.ctx)
	after, err := data.CurrentPhoto(now, per.IDName, "", "synthetic")
	require.NoError(t, err)
	require.NotEqual(t, prior, after)
}

// verifyCarry25 同一原件与同一录入值的两处定位都指向新修订。
func (f entryGuard) verifyCarry25(t *testing.T, tx *ent.Tx, m data.EntryMaterials, asset int64) {
	t.Helper()
	d := tx.HcmPerDocket.Query().OnlyX(f.ctx)
	var c data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &c))
	require.Len(t, c.Originals.Files, 1)
	require.Equal(t, asset, c.Originals.Files[0].ID)
	require.Equal(t, fmt.Sprintf("entry/%d/identity.photo/ID_BOTH/1", d.RevisionID), c.Originals.Files[0].Scope)
	require.Equal(t, fmt.Sprintf("entry/%d/name", d.RevisionID), c.Comparisons[per.IDName].Scope)
	q, err := m.Store.EntryCandidate(f.ctx, tx, d)
	require.NoError(t, err)
	require.Equal(t, "合成甲", q.Name)
}
