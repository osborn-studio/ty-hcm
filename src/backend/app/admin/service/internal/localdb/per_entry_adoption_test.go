// 采用密封版本前重新装入真实工作集合，不能用只看得见的一个公司代替全部公司。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0026LiveUses 原工作全量相同且经办身份一致才能同时切换两家公司。
func TestPER0026LiveUses(t *testing.T) {
	f, req, uses := phoneAdoption26(t)
	g := req.Decision.Current.Submitter
	run := func(tx *ent.Tx) error { return req.Apply(f.ctx, tx) }
	require.ErrorIs(t, f.write(run), roles.ErrConflict)
	req.Version.Uses = append([]data.ProfileUse{}, uses...)
	req.Version.Uses[1].Company = "other"
	require.ErrorIs(t, f.write(run), roles.ErrConflict)
	req.Version.Uses = uses
	// 实际工作正确时仍须核对真实经办和资料证据。
	req.Decision.Current.Submitter.Binding++
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	req.Decision.Current.Submitter = g
	require.ErrorIs(t, f.write(run), data.ErrPERDependency)
	require.Zero(t, f.db.Client.HcmPerProfile.Query().Where(hcmperprofile.FieldCode("PHONE")).CountX(f.ctx))
	req.Materials = phoneProof26(req)
	require.NoError(t, f.write(run))
	require.Equal(t, 2, f.db.Client.HcmPerProfile.Query().CountX(f.ctx))
	require.Equal(t, 4, f.db.Client.HcmPerRetention.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// phoneAdoption26 准备同一主体的两家公司用途以及只包含一家公司的申请。
func phoneAdoption26(t *testing.T) (entryGuard, service.ProfileApplication, []data.ProfileUse) {
	t.Helper()
	f, k := sharedEntry(t)
	a := k.Operator.Actor
	uses := []data.ProfileUse{}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		uses, err = data.LockProfileWorks(f.ctx, tx, data.ProfileWorkQuery{Tenant: int64(a.TenantID), Person: k.Root, At: k.Operator.At})
		return err
	}))
	// 核定范围和采用范围分开保留，才能测试两者不一致。
	works := []int64{uses[0].Work, uses[1].Work}
	g := per.ProfileGrant{Member: int64(a.MembershipID), Binding: k.Operator.Binding, Epoch: 1, Actor: k.Operator.Person, Action: "changePhone", Authority: "approved", Works: works}
	now := service.ProfileContext{Tenant: int64(a.TenantID), Book: a.BookID, Subject: "subject", Works: works, Submitter: g, Basis: "basis", Profile: "original"}
	req := service.ProfileApplication{Operator: k.Operator, Decision: service.ProfileDecision{Field: "PHONE", Current: now}}
	req.Version = data.ProfileAdoption{Tenant: now.Tenant, Person: k.Root, At: k.Operator.At, Command: f.command("changePhone", "operator"),
		Secret: f.secret(k.Root, "PHONE"), Field: "PHONE", Uses: uses[:1]}
	return f, req, uses
}

// phoneProof26 证明只适用于已核的资料版本、经办授权和密封值。
func phoneProof26(req service.ProfileApplication) func(context.Context, *ent.Tx, service.ProfileDecision, data.ProfileAdoption) error {
	now := req.Decision.Current
	g := now.Submitter
	return func(_ context.Context, tx *ent.Tx, p service.ProfileDecision, v data.ProfileAdoption) error {
		if tx == nil || p.Current.Basis != now.Basis || p.Current.Submitter.Authority != g.Authority || v.Secret != req.Version.Secret {
			return roles.ErrForbidden
		}
		return nil
	}
}
