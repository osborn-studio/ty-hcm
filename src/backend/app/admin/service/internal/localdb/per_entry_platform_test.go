// 平台核实必须在公共锁内完成，并绑定这一次查键确定的账号。
package localdb

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
)

// platform24 只在测试中提供合成的当面核实结论。
type platform24 struct{ checked data.Activation }

// VerifyActivation 使用固定的已核主体以验证换人时办理被拒绝。
func (p platform24) VerifyActivation(context.Context, *ent.Tx, service.ActivationClaim) (data.Activation, error) {
	return p.checked, nil
}

// actor 仅在合成库用实际成员构造平台身份。
func (f entryGuard) actor() roles.Actor {
	return roles.Actor{TenantID: f.hr.TenantID, UserID: f.hr.UserID, MembershipID: f.hr.MembershipID, BookID: f.draft.Registration.Book}
}

// TestPER0024PlatformLock 错目标不透出单次凭据，正确匹配才能签发。
func TestPER0024PlatformLock(t *testing.T) {
	f := issuedGuard(t)
	r := f.db.Client.HcmPerEntryAccess.Query().OnlyX(f.ctx)
	a := f.draft.Registration
	v := data.Activation{Tenant: a.Tenant, User: uint32(r.UserID), Operator: f.hr.UserID, Command: f.command("issueTicket", "operator"),
		Epoch: r.Epoch, Subject: a.Subject, At: a.At, Expires: a.At.Add(time.Hour), Proof: "face"}
	s := service.ActivationService{Actor: f.actor(), Target: f.hr.UserID, Platform: platform24{v}}
	run := func(tx *ent.Tx) error {
		_, err := s.Issue(f.ctx, tx)
		return err
	}
	// 平台核准的本人账号必须和本次锁定的目标一致。
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	require.Zero(t, f.db.Client.HcmPerActivation.Query().CountX(f.ctx))
	s.Target = v.User
	require.NoError(t, f.write(run))
	require.Equal(t, 1, f.db.Client.HcmPerActivation.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
