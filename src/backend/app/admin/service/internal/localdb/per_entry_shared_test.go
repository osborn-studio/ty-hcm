// 真实入职单在公共企业锁内复核本人、工作和正在使用的整卡。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sharedEntry 在同一主体下建立跨公司工作和待核新卡。
func sharedEntry(t *testing.T) (entryGuard, data.EntryProfileCheck) {
	t.Helper()
	f := guardedEntry(t)
	f.draft.Registration.Subject = "subject"
	_, err := f.issue()
	require.NoError(t, err)
	card := f.pendingCard(t)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	a := f.actor()
	a.Epoch = 1
	// 故意提供过时的步骤与卡号，验证它们被锁内真实记录覆盖。
	op := data.EntryOperator{Actor: a, Binding: d.OwnerBindingID, Person: "operator", At: card.Adoption.At}
	k := data.EntryProfileCheck{Operator: op, Revision: d.RevisionID, Root: card.Adoption.Person}
	k.Profile = perstore.EntryProfile{Stage: "APPROVED", WasShared: true, Missing: perstore.IDPhoto, CurrentCard: 999}
	k.Materials = func(_ context.Context, tx *ent.Tx, v data.EntryProfileCheck) error {
		if tx == nil || v.Root != card.Adoption.Person || v.Revision != d.RevisionID || !v.Profile.Shared {
			return roles.ErrForbidden
		}
		return nil
	}
	return f, k
}

// TestPER0025SharedScope 有工作只读原值，待核新卡不能替换当前卡，禁止借用其他成员。
func TestPER0025SharedScope(t *testing.T) {
	f, k := sharedEntry(t)
	var plan perstore.EntryPlan
	check := func(tx *ent.Tx) error {
		var err error
		plan, err = k.Reconcile(f.ctx, tx)
		return err
	}
	require.NoError(t, f.write(check))
	require.True(t, plan.ReadOnly)
	require.True(t, plan.AllowChange(perstore.IDPhoto))
	require.False(t, plan.AllowChange(perstore.NameValue))
	// 恢复资料时沿用已采用版本，不能把待核卡带入确认。
	k.Profile.Recovery = true
	require.NoError(t, f.write(check))
	require.Equal(t, "RECHECK", plan.Stage)
	require.Equal(t, f.db.Client.HcmPerProfile.Query().OnlyX(f.ctx).ID, plan.UseCard)
	k.Operator.Actor.MembershipID++
	require.ErrorIs(t, f.write(check), roles.ErrForbidden)
}

// TestPER0025SharedRecovery 已送入职优先，恢复和资料变更不得覆盖送审内容。
func TestPER0025SharedRecovery(t *testing.T) {
	f, k := sharedEntry(t)
	c, ctx := f.db.Client, f.ctx
	row := c.HcmPerDocket.Query().OnlyX(ctx)
	c.HcmPerDocket.UpdateOne(row).SetStage("APPROVING").ClearWriterRef().AddVersion(1).ExecX(ctx)
	for _, stage := range []string{"RETURN_FIRST", "HOLD_RECOVERY"} {
		// 恢复申请与普通变更在已有送审单时走不同的阻止路径。
		require.NoError(t, f.write(func(tx *ent.Tx) error {
			plan, err := k.Reconcile(ctx, tx)
			if err == nil {
				require.Equal(t, stage, plan.Stage)
			}
			return err
		}))
		k.Profile.Recovery = true
	}
	verifyEntryGuard(t, f.db)
}

// TestPER0025BlockedCard 核对人失权等待重派仍属在办，原申请失效后方可继续入职送审。
func TestPER0025BlockedCard(t *testing.T) {
	f, k := sharedEntry(t)
	c, ctx := f.db.Client, f.ctx
	docket := c.HcmPerDocket.Query().OnlyX(ctx)
	c.HcmPerDocket.UpdateOne(docket).SetStage("VERIFY").ClearWriterRef().AddVersion(1).ExecX(ctx)
	k.Profile.Missing = 0
	review := c.HcmPerReview.Query().OnlyX(ctx)
	for _, state := range []string{"PENDING", "BLOCKED", "INVALID"} {
		if state != "PENDING" {
			review = c.HcmPerReview.UpdateOne(review).SetState(state).AddGeneration(1).AddVersion(1).SaveX(ctx)
		}
		// 只有待核申请真正失效才解除提交限制，换代等待仍属在办。
		var plan perstore.EntryPlan
		require.NoError(t, f.write(func(tx *ent.Tx) error {
			var err error
			plan, err = k.Reconcile(ctx, tx)
			return err
		}))
		require.Equal(t, "VERIFY", plan.Stage)
		require.Equal(t, state == "INVALID", plan.MaySubmit, state)
	}
	verifyEntryGuard(t, f.db)
}

// TestPER0025MissingMaterials 未取得历史确认和差异证据不返回可修改计划。
func TestPER0025MissingMaterials(t *testing.T) {
	f, k := sharedEntry(t)
	k.Materials = nil
	err := f.write(func(tx *ent.Tx) error {
		_, err := k.Reconcile(f.ctx, tx)
		return err
	})
	require.ErrorIs(t, err, data.ErrPERDependency)
}
