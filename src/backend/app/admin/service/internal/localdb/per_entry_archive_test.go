// 冻结授权必须对应实际人事参与行。接手人不能替换原提交或批准身份。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0026Archive 仅保存参与和审批动作不足以恢复原冻结授权。
func TestPER0026Archive(t *testing.T) {
	f := issuedGuard(t)
	f.arrivalDraft(t)
	ctx := f.ctx
	d := f.db.Client.HcmPerDocket.Query().OnlyX(ctx)
	key := per.ApprovalKey{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Kind: "PER_ENTRY"}
	member, binding := f.checker()
	grant := per.ProfileGrant{Member: member, Binding: binding, Epoch: 1, Actor: "other", Action: "approveEntry", Authority: "original", Works: []int64{3, 7}}
	f.freezeProfile26(t, d, key, grant)
	f.checkFrozen26(t, key, grant)
	verifyEntryGuard(t, f.db)
}

// checkFrozen26 授权代次、范围或单据类型发生变化均不能复用原批准。
func (f entryGuard) checkFrozen26(t *testing.T, key per.ApprovalKey, grant per.ProfileGrant) {
	t.Helper()
	ctx := f.ctx
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		archive := directory.ProfileArchive{Ctx: ctx, Tx: tx}
		require.True(t, key.Matches(archive, grant))
		changed := grant
		changed.Epoch++
		require.False(t, key.Matches(archive, changed))
		// 完整公司范围和原单类型都属于核准内容。
		changed = grant
		changed.Works = []int64{3}
		require.False(t, key.Matches(archive, changed))
		key.Kind = "ID"
		require.False(t, key.Matches(archive, grant))
		return nil
	}))
}

// freezeProfile26 逐步补齐真实批准参与与动作，仍在同一事务冻结原授权。
func (f entryGuard) freezeProfile26(t *testing.T, d *ent.HcmPerDocket, key per.ApprovalKey, grant per.ProfileGrant) {
	t.Helper()
	ctx, member, binding := f.ctx, grant.Member, grant.Binding
	cmd := f.command("PER_APPROVE", "other")
	part := perstore.DocketParticipant{Docket: d, CommandID: cmd, Role: "APPROVER", Actor: flow.Actor{MemberID: uint32(member), BindingID: binding, PersonKey: "other"}}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		archive := directory.ProfileArchive{Ctx: ctx, Tx: tx}
		require.ErrorIs(t, archive.Freeze(key, cmd, grant), roles.ErrConflict)
		require.NoError(t, part.Add(ctx, tx))
		wrong := key
		wrong.Kind = "NAME"
		require.ErrorIs(t, archive.Freeze(wrong, cmd, grant), roles.ErrConflict)
		require.False(t, key.Matches(archive, grant))
		// 终审动作与批准参与同命令，缺少其一不能借用。
		require.ErrorIs(t, archive.Freeze(key, cmd, grant), roles.ErrConflict)
		tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(key.Revision).SetMemberID(member).
			SetBindingID(binding).SetActorKey("other").SetCommandID(cmd).SetEventKey("APPROVE").SetEdition(1).SetBasis([]byte("{}")).SetDigest(d.BasisDigest).ExecX(ctx)
		return archive.Freeze(key, cmd, grant)
	}))
}
