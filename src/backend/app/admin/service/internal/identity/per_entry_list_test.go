// 本人列表只取会话对应的原单，不接受任意人员编号。
package identity

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"
)

// moreEntry 同一员工多份正式原单，逐单控制状态与截止。
func moreEntry(f fixture, e *ent.HcmPerEntryAccess, key string) *ent.HcmPerEntryAccess {
	c := f.db.HcmCase.Create().SetTenantID(e.TenantID).SetBookID(e.BookID).SetBusinessCode("PER").SetObjectKey(key).SetCompanyKey("company").SaveX(f.ctx)
	return f.db.HcmPerEntryAccess.Create().SetTenantID(e.TenantID).SetBookID(e.BookID).SetCaseID(c.ID).SetUserID(e.UserID).
		SetRegistrationID(c.ID + 50).SetMemberID(e.MemberID).SetEpoch(e.Epoch).SetBindingID(*e.BindingID).SetDedicated(true).SetState("WRITABLE").SaveX(f.ctx)
}

// TestPER0024List 只列本人可读单，取消保留状态，过期、其他绑定和错代不出现。
func TestPER0024List(t *testing.T) {
	f, e := entrySessionFixture(t, true)
	token := f.login(t)
	other := moreEntry(f, e, "other")
	f.db.HcmPerEntryAccess.UpdateOne(other).SetBindingID(999).ExecX(f.ctx)
	old := moreEntry(f, e, "old")
	f.db.HcmPerEntryAccess.UpdateOne(old).SetEpoch(e.Epoch + 1).ExecX(f.ctx)
	expired := moreEntry(f, e, "expired")
	f.db.HcmPerEntryAccess.UpdateOne(expired).SetExpiresAt(time.Now().Add(-time.Hour)).ExecX(f.ctx)
	// 取消单仅留状态信息。
	status := moreEntry(f, e, "status")
	f.db.HcmPerEntryAccess.UpdateOne(status).SetState("CANCELLED").SetExpiresAt(time.Now().Add(time.Hour)).ExecX(f.ctx)
	result, err := f.manager.EntryList(f.ctx, token.Access)
	require.NoError(t, err)
	require.Len(t, result, 2)
	require.Equal(t, e.ID, result[0].Scope.Access)
	require.Equal(t, status.ID, result[1].Scope.Access)
	require.True(t, result[1].StatusOnly)
}

// TestPER0024ListRevoked 轮换令牌不可读业务列表，换绑重登后也不能沿用旧授权。
func TestPER0024ListRevoked(t *testing.T) {
	f, e := entrySessionFixture(t, false)
	token := f.login(t)
	_, err := f.manager.EntryList(f.ctx, token.Refresh)
	require.Error(t, err)
	f.db.HcmPersonBinding.UpdateOneID(*e.BindingID).SetEndedAt(time.Now()).ExecX(f.ctx)
	result, err := f.manager.EntryList(f.ctx, token.Access)
	require.Error(t, err)
	require.Empty(t, result)
}
