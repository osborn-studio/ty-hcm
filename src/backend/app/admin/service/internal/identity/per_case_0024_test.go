// 本人目的会话仍使用平台签发、轮换和吊销，不能拿它进入普通接口。
package identity

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"
)

// entrySessionFixture 准备同一账号当前的绑定、主成员和入职原单。
func entrySessionFixture(t *testing.T, dedicated bool) (fixture, *ent.HcmPerEntryAccess) {
	f := newFixture(t)
	uid, tenant := int64(f.userID), int64(f.tenantID)
	b := f.db.HcmPersonBinding.Create().SetUserID(uid).SetPersonKey("new").SetEvidenceRef("verified").SetBoundAt(time.Now().Add(-time.Hour)).SaveX(f.ctx)
	c := f.db.HcmCase.Create().SetTenantID(tenant).SetBookID(12).SetBusinessCode("PER").SetObjectKey("entry").SetCompanyKey("company").SaveX(f.ctx)
	e := f.db.HcmPerEntryAccess.Create().SetTenantID(tenant).SetBookID(c.BookID).SetCaseID(c.ID).SetUserID(uid).
		SetRegistrationID(31).SetMemberID(int64(f.memberID)).SetEpoch(1).SetBindingID(b.ID).SetDedicated(dedicated).SetState("WRITABLE").SaveX(f.ctx)
	return f, e
}

// TestPER0024Only 专用账号只认本人入口及本单，普通访问和选账均拒绝。
func TestPER0024Only(t *testing.T) {
	f, e := entrySessionFixture(t, true)
	f.manager.EnableBookSelection()
	token := f.login(t)
	_, err := f.manager.Resolve(f.ctx, token.Access)
	require.ErrorIs(t, err, ErrUnauthenticated)
	_, err = f.manager.SelectBook(f.ctx, token.Access, e.BookID)
	require.Error(t, err)
	// 不认识的用途和篡改单号不能通过。
	for _, action := range []string{"RESET", "BOOK", "OTHER", "GENERIC_DOWNLOAD"} {
		_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID, action)
		require.Error(t, err)
	}
	_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID+1, "DETAIL")
	require.Error(t, err)
	mine, err := f.manager.EntrySession(f.ctx, token.Access, e.CaseID, "DETAIL")
	require.NoError(t, err)
	require.Equal(t, e.BookID, mine.Book)
}

// TestPER0024Employee 在职会话仍可正常使用，取消后只看状态，换绑立即失效。
func TestPER0024Employee(t *testing.T) {
	f, e := entrySessionFixture(t, false)
	token := f.login(t)
	_, err := f.manager.Resolve(f.ctx, token.Access)
	require.NoError(t, err)
	_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID, "UPLOAD")
	require.NoError(t, err)
	// 取消后不能以文件访问越界。
	f.db.HcmPerEntryAccess.UpdateOne(e).SetState("CANCELLED").SetExpiresAt(time.Now().Add(time.Hour)).ExecX(f.ctx)
	_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID, "DOWNLOAD")
	require.Error(t, err)
	_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID, "STATUS")
	require.NoError(t, err)
	f.db.HcmPersonBinding.UpdateOneID(*e.BindingID).SetEndedAt(time.Now()).ExecX(f.ctx)
	_, err = f.manager.EntrySession(f.ctx, token.Access, e.CaseID, "STATUS")
	require.Error(t, err)
}
