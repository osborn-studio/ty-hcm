// 管理员恢复只认口令凭据，账号绑定了飞书不影响恢复，也不会在恢复时丢失。
package main

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// TestRecoverWithFeishu 恢复对象已经绑定飞书时，恢复结果与没有绑定时相同，绑定原样保留。
func TestRecoverWithFeishu(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	id := "ou_" + rand.Text()
	link := f.db.Client.UserCredential.Create().SetTenantID(uint32(f.book.TenantID)).SetUserID(f.uid).SetIdentityType("ENTERPRISE_SSO").
		SetCredentialType("SSO_TOKEN").SetProvider("feishu-000000000000").SetProviderAccountID(id).SetIdentifier(id).
		SetIsPrimary(false).SetStatus("ENABLED").SaveX(f.ctx)
	initial := f.db.Client.HcmGrant.Query().OnlyX(f.ctx)
	// 与自然到期用例走同一条恢复路径和同一组核对。
	require.NoError(t, recoverAdmin(f.ctx, f.db))
	f.assertNewRevision(t, initial)
	f.assertLogin(t)
	kept := f.db.Client.UserCredential.Query().Where(usercredential.ID(link.ID)).OnlyX(f.ctx)
	require.Equal(t, id, *kept.ProviderAccountID)
	require.Equal(t, usercredential.StatusEnabled, *kept.Status)
	require.Nil(t, kept.DeletedAt)
}
