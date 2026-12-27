// 首次送审遇到同名时同事务建核对行和任务池，失权只留 BLOCKED 不阻塞提交。
package localdb

import (
	"context"
	"strings"
	"testing"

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
			f, cand := dispatchSubmit(t, blocked)
			checkDispatch(t, f, name, cand)
		})
	}
}

// dispatchSubmit 采用姓名后出现同名人，提交一次并按需装配有资格的来源。
func dispatchSubmit(t *testing.T, blocked bool) (entryGuard, int64) {
	t.Helper()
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
	w.Store = dispatchStore(m.Store, f, blocked)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }))
	return f, cand.ID
}

// dispatchStore 未失权时装配一个独立来源，失权时保持空。
func dispatchStore(st data.SecretRepo, f entryGuard, blocked bool) data.SecretRepo {
	if blocked {
		return st
	}
	member, binding := f.checker()
	st.Reviewers = func(context.Context, *ent.Tx, data.NameDispatch) ([]perstore.NameSource, error) {
		return []perstore.NameSource{{Actor: flow.Actor{MemberID: uint32(member), BindingID: binding, PersonKey: "other"}, Source: "direct:1", Digest: strings.Repeat("c", 64)}}, nil
	}
	return st
}

// checkDispatch 候选行代次、摘要与任务池条数都要与本代一致。
func checkDispatch(t *testing.T, f entryGuard, name string, cand int64) {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	rows := f.db.Client.HcmPerReview.Query().Where(review.Kind("NAME")).AllX(f.ctx)
	require.Len(t, rows, 1)
	require.Equal(t, "VERIFY", d.Stage)
	require.Equal(t, cand, *rows[0].CandidateID)
	require.Equal(t, d.MatchEpoch, int64(rows[0].Generation))
	require.Equal(t, d.MatchEpoch, *rows[0].MatchEpoch)
	require.Equal(t, d.BasisDigest, rows[0].BasisDigest)
	require.NotEmpty(t, rows[0].SetDigest)
	require.Equal(t, name, rows[0].State)
	// 只有有资格的来源才落在任务池，挂起组不设默认处理人。
	require.Equal(t, map[string]int{"PENDING": 1, "BLOCKED": 0}[name], f.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(rows[0].ID)).CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
