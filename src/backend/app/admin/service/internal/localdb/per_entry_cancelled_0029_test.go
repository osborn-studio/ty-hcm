// 拆回只被未结冲突或合并后生效事实阻断。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
	"time"
)

// TestPER0029Cancelled 正在办理的调动受阻，取消后没有生效记录可以继续拆回。
func TestPER0029Cancelled(t *testing.T) {
	f := guardedEntry(t)
	q := f.splitDraft29(t)
	f.assertSplit29(t, q, "READY")
	f.draft.Registration.Subject = q.Check.From.Key
	c, ctx := f.db.Client, f.ctx
	r := c.HcmRevision.GetX(ctx, f.revision(t, "other", "transfer"))
	row := c.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind("TRANSFER").SetSubjectKey(*r.SubjectKey).SetCompanyKey("other").SetOrgID(int64(f.draft.Store)).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("PENDING").SetFillMode("SELF").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(f.draft.Registration.BodyDigest).SetForm([]byte("{}")).SaveX(ctx)
	// 同一张单在途有冲突，随后只有取消变更，清单和任职均未生效。
	f.blockedRevision29(t, q, r.ID)
	require.NoError(t, c.HcmPerDocket.UpdateOne(row).SetStage("CANCELLED").AddVersion(1).Exec(ctx))
	f.assertSplit29(t, q, "READY")
	// 另一张调动确已生效时，仍然必须指向该张记录。
	rev := f.revision(t, "other", "transfer")
	f.applied29(c.HcmRevision.GetX(ctx, rev), time.Now().UTC())
	f.blockedRevision29(t, q, rev)
	verifyEntryGuard(t, f.db)
}

// blockedRevision29 不仅检查阻断，还核对锁内返回的实际冲突来源。
func (f entryGuard) blockedRevision29(t *testing.T, q directory.ResolutionApplication, rev int64) {
	t.Helper()
	q.Operator.At = time.Now().UTC()
	q.Check.At = q.Operator.At
	q.Raw = []byte("synthetic")
	var plan directory.ResolutionPlan
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		plan, err = q.Evaluate(f.ctx, tx)
		return err
	}))
	require.Equal(t, "BLOCKED", plan.State)
	require.Equal(t, rev, plan.BlockingRevision)
	require.Equal(t, make([]byte, len(q.Raw)), q.Raw)
}
