// P42、P84、原6 在真实账号、两份生效工作和锁内变更命令上复核权限。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// TestPER0026ActualSelf 员工本人及已核实为该员工的另一账号均不得更改本人手机。
func TestPER0026ActualSelf(t *testing.T) {
	for _, mode := range []string{"员工账号", "经办已归入本人档案"} {
		t.Run(mode, func(t *testing.T) {
			f, req, uses := phoneAdoption26(t)
			req.Version.Uses = uses
			f.asSubject26(t, &req, mode)
			err := f.write(func(tx *ent.Tx) error { return req.Apply(f.ctx, tx) })
			require.ErrorIs(t, err, roles.ErrForbidden)
			require.Zero(t, f.db.Client.HcmPerProfile.Query().Where(v.FieldCode("PHONE")).CountX(f.ctx))
			verifyEntryGuard(t, f.db)
		})
	}
}

// asSubject26 在同一企业取得员工真实绑定，或在冻结后将经办人别名归入本人的档案。
func (f entryGuard) asSubject26(t *testing.T, req *service.ProfileApplication, mode string) {
	t.Helper()
	o, g := &req.Operator, &req.Decision.Current.Submitter
	if mode == "员工账号" {
		s := f.activeForm(t).Session
		o.Actor.UserID, o.Actor.MembershipID, o.Binding, o.Person = s.User, s.Member, s.Binding, "subject"
		g.Actor, g.Binding, g.Member = o.Person, o.Binding, int64(s.Member)
		req.Version.Command = f.command("changePhone", "subject")
		return
	}
	// 原授权快照尚无别名，本次锁内应以最新归属为准。
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	f.db.Client.HcmPerPerson.Create().SetTenantID(d.TenantID).SetOriginBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetPersonKey(o.Person).SetCanonicalID(req.Version.Person).SetPersonNo("alias").SetDisplayName("核实别名").
		SetProofRef("verified").SetState("MERGED").ExecX(f.ctx)
}

// TestPER0026GrantChange 同一人在相同范围只能以当前完整授权办理，撤权后不得靠旧输入继续。
func TestPER0026GrantChange(t *testing.T) {
	f, req, uses := phoneAdoption26(t)
	req.Version.Uses = uses
	k := &req.Decision.Current
	base := k.Submitter
	change := func(tx *ent.Tx) error { return req.Apply(f.ctx, tx) }
	k.Submitter.Action = "viewStore"
	require.ErrorIs(t, f.write(change), roles.ErrForbidden)
	// 有完整授权才到达材料验证，未装配正式资料端口时继续拒绝写入。
	k.Submitter = base
	require.ErrorIs(t, f.write(change), data.ErrPERDependency)
	k.Submitter.Authority = ""
	require.ErrorIs(t, f.write(change), roles.ErrForbidden)
	k.Submitter = base
	k.Submitter.Works = k.Works[1:]
	require.ErrorIs(t, f.write(change), roles.ErrForbidden)
	require.Zero(t, f.db.Client.HcmPerProfile.Query().Where(v.FieldCode("PHONE")).CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
