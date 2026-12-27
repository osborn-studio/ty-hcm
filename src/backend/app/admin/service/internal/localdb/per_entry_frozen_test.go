// 在企业锁内对照审批实际写入的办理阶段，防止跨公司共用资料错判。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0025FrozenStage 资料受影响时在审先退回，批准后保持受阻，恢复均暂缓。
func TestPER0025FrozenStage(t *testing.T) {
	f, k := sharedEntry(t)
	row := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	// 使用送审和批准实际落库的阶段。
	for _, step := range []struct {
		stage string // 当前办理阶段
		want  string // 资料有变时的处理结果
	}{{"PENDING", "RETURN_FIRST"}, {"ARRIVAL", "BLOCKED"}} {
		f.db.Client.HcmPerDocket.UpdateOne(row).SetStage(step.stage).ClearWriterRef().AddVersion(1).ExecX(f.ctx)
		// 同一办理分别检查资料变化和另一公司恢复。
		for index, want := range []string{step.want, "HOLD_RECOVERY"} {
			k.Profile.Recovery = index == 1
			require.NoError(t, f.write(func(tx *ent.Tx) error {
				plan, err := k.Reconcile(f.ctx, tx)
				require.Equal(t, want, plan.Stage, step.stage)
				return err
			}))
		}
	}
}

// TestPER0027FrozenStage 另一公司入职已送审，原卡核对不能切换现值，退回后允许核对。
func TestPER0027FrozenStage(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	c, ctx := f.db.Client, f.ctx
	row := c.HcmPerDocket.Query().Where(d.Kind("ENTRY")).OnlyX(ctx)
	// 已核别名关联的他司原单同样阻止核卡。
	a := q.Command.Adoption
	c.HcmPerPerson.Create().SetTenantID(a.Tenant).SetPersonKey(row.SubjectKey).SetCanonicalID(a.Person).SetPersonNo("other-alias").SetDisplayName("已核别名").SetProofRef("verified").SetState("MERGED").SetRevisionID(row.RevisionID).SetOriginBookID(row.BookID).SaveX(ctx)
	confirm := func(tx *ent.Tx) error { return q.Confirm(ctx, tx) }
	// 冻结期不允许写入，退回后原请求仍可成功。
	for _, stage := range []string{"PENDING", "ARRIVAL"} {
		c.HcmPerDocket.UpdateOne(row).SetStage(stage).ClearWriterRef().AddVersion(1).ExecX(ctx)
		require.ErrorIs(t, f.write(confirm), roles.ErrConflict, stage)
		require.Equal(t, a.Previous, c.HcmPerProfile.Query().OnlyX(ctx).ID)
	}
	c.HcmPerDocket.UpdateOne(row).SetStage("VERIFY").AddVersion(1).ExecX(ctx)
	require.NoError(t, f.write(confirm))
}
