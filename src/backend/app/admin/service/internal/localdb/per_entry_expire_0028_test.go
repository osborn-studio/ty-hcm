// 同名组的有效期和核对人的任务来源分别核实。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0028FinishedGroup 最后一位核对人已办完，新增同名档仍须整组重新核实。
func TestPER0028FinishedGroup(t *testing.T) {
	f := issuedGuard(t)
	q, v := f.nameReview(t)
	v.shown = true
	q.Views = v
	require.NoError(t, f.write(func(tx *ent.Tx) error { return q.Record(f.ctx, tx) }))
	pool := f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool)
	require.NotNil(t, pool.ClosedAt)
	invalidate := func(tx *ent.Tx) error { return q.InvalidateChanged(f.ctx, tx) }
	require.ErrorIs(t, f.write(invalidate), roles.ErrConflict)
	// 旧核查人的待办已经关闭，原件和原判定仍然保留。
	a := f.draft.Registration
	f.db.Client.HcmPerPerson.Create().SetTenantID(int64(a.Tenant)).SetOriginBookID(a.Book).SetRevisionID(f.revision(t, "extra", "entry")).
		SetPersonKey("third").SetPersonNo("third").SetDisplayName(a.Name).SetProofRef("verified").SetState("ACTIVE").ExecX(f.ctx)
	require.NoError(t, f.write(invalidate))
	require.ErrorIs(t, f.write(invalidate), roles.ErrConflict)
	old := f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Review)
	require.Equal(t, "INVALID", old.State)
	require.Equal(t, q.Command.Check.Verdict, *old.Verdict)
	require.Equal(t, q.Command.Check.Proof, *old.ProofID)
	require.Equal(t, pool.Version, f.db.Client.HcmPerTaskPool.GetX(f.ctx, pool.ID).Version)
	require.Equal(t, q.Command.Set.Epoch+1, f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).MatchEpoch)
}

// TestPER0028EditedGroup 修改身份依据先核销原同名组，本人与代录均只升一代。
func TestPER0028EditedGroup(t *testing.T) {
	for _, mode := range []string{"SELF", "PROXY"} {
		t.Run(mode, func(t *testing.T) {
			f := issuedGuard(t)
			m := f.materials25(t)
			q, _ := f.nameReview(t)
			if mode == "SELF" {
				require.NoError(t, f.write(func(tx *ent.Tx) error {
					return m.Save(f.ctx, tx, map[string]string{"identity.kind": "PASSPORT", "identity.number": "A01234567"})
				}))
			} else {
				f.proxyName28(t, m)
			}
			// 检查真实持久化结果，单改原单的组代不足以收回任务。
			require.Equal(t, "INVALID", f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Review).State)
			require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
			require.Equal(t, q.Command.Set.Epoch+1, f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).MatchEpoch)
		})
	}
}

// proxyName28 经办接过填写权，再按原命令的受控资料更正姓名。
func (f entryGuard) proxyName28(t *testing.T, m data.EntryMaterials) {
	t.Helper()
	q := f.review()
	q.Action = "TO_PROXY"
	q.Reason = f.seal25(t, m.Store, q, "REASON")
	save := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }
	require.NoError(t, f.write(save))
	q = f.review()
	q.Action = "PROXY_SAVE"
	q.Values = map[string]int64{"name": f.proxyValue25(t, m.Store, q, data.SecretWrite{Item: "NAME", Plain: []byte("更正后姓名")})}
	require.NoError(t, f.write(save))
}
