// 首次送审遇到同名时同事务建核对行和任务池，失权只留 BLOCKED 不阻塞提交。
package localdb

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0070FirstDispatch 候选行按当前代次和摘要写入，任务池只派有资格的来源。
func TestPER0070FirstDispatch(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		name := "PENDING"
		if blocked {
			name = "BLOCKED"
		}
		t.Run(name, func(t *testing.T) {
			f := issuedGuard(t)
			a := f.draft.Registration
			m := f.materials25(t)
			require.NoError(t, f.write(func(tx *ent.Tx) error {
				return m.Save(f.ctx, tx, map[string]string{"name": a.Name, "identity.kind": "CN_ID", "identity.number": "SYNTHETIC012345"})
			}))
			w := m.Write
			w.Command = m.Command
			// 密封资料已升版，提交必须使用同一原单的当前修订版本。
			d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
			w.Target.Version, w.Target.Epoch = d.Version, d.FillEpoch
			// 采用姓名后再出现同名人，才是首次送审需要派发的弱匹配。
			cand := f.db.Client.HcmPerPerson.Create().SetTenantID(int64(a.Tenant)).SetOriginBookID(a.Book).SetRevisionID(f.revision(t, "other", "entry")).
				SetPersonKey("same").SetPersonNo("same").SetDisplayName(a.Name).SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
			w.Submit = true
			w.Truth = f.proof(w.Target.Revision, data.ReviewClaim{Member: int64(w.Session.Member), Binding: w.Session.Binding, Actor: a.Subject})
			st := m.Store
			if !blocked {
				member, binding := f.checker()
				st.Reviewers = func(context.Context, *ent.Tx, *ent.HcmPerDocket, perstore.CandidateSet, time.Time) ([]perstore.NameSource, error) {
					return []perstore.NameSource{{Actor: flow.Actor{MemberID: uint32(member), BindingID: binding, PersonKey: "other"}, Source: "direct:1", Digest: strings.Repeat("c", 64)}}, nil
				}
			}
			w.Store = st
			require.NoError(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }))
			d = f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
			rows := f.db.Client.HcmPerReview.Query().Where(review.Kind("NAME")).AllX(f.ctx)
			require.Len(t, rows, 1)
			require.Equal(t, "VERIFY", d.Stage)
			require.Equal(t, cand.ID, *rows[0].CandidateID)
			require.Equal(t, d.MatchEpoch, int64(rows[0].Generation))
			require.Equal(t, d.MatchEpoch, *rows[0].MatchEpoch)
			require.Equal(t, d.BasisDigest, rows[0].BasisDigest)
			require.NotEmpty(t, rows[0].SetDigest)
			require.Equal(t, name, rows[0].State)
			require.Equal(t, map[bool]int{false: 1, true: 0}[blocked], f.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(rows[0].ID)).CountX(f.ctx))
			verifyEntryGuard(t, f.db)
		})
	}
}
