// 双档核查按企业批读不同账套的工作、号主、账号、资料和交接，不能先按当前公司筛掉。
package data

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// resolutionSeed 旧公司、另一家公司的实际工作和未解绑账号。
func resolutionSeed(ctx context.Context, c *ent.Client) ResolutionPair {
	a := profilePerson(ctx, c, "A", nil)
	b := profilePerson(ctx, c, "B", nil)
	c.HcmPerPerson.UpdateOne(b).SetOriginBookID(2).ExecX(ctx)
	j := profileEmployment(ctx, c, a.ID, "Asia/Shanghai")
	profileEmployment(ctx, c, b.ID, "UTC")
	owner := c.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey(j.EmployerKey).SetStaffNo("Y00001").
		SetSubjectKey(a.PersonKey).SetProofKey("origin").SetRevisionID(1).SaveX(ctx)
	c.HcmPerStaffUse.Create().SetTenantID(1).SetCompanyKey(j.EmployerKey).SetPersonID(a.ID).SetOwnerID(owner.ID).
		SetEmploymentID(j.ID).SetRole("WORK").SetRevisionID(1).SetOriginBookID(j.OriginBookID).SetValidFrom(j.ValidFrom).ExecX(ctx)
	c.HcmPersonBinding.Create().SetPersonKey(b.PersonKey).SetUserID(71).SetBoundAt(time.Now()).SetEvidenceRef("check").ExecX(ctx)
	return ResolutionPair{Tenant: 1, From: b.ID, To: a.ID, Kind: "MERGE"}
}

// lockedResolution 只读核实采用独立事务，完成即回滚，业务写入不在此开放。
func lockedResolution(ctx context.Context, c *ent.Client, q ResolutionPair) (*ResolutionFacts, error) {
	tx, err := c.Tx(ctx)
	if err != nil {
		return nil, err
	}
	facts, err := LockResolutionPair(ctx, tx, q)
	if rollback := tx.Rollback(); rollback != nil {
		return nil, rollback
	}
	return facts, err
}

// TestPER0029Lock 双账套全部工作、账号和号主在同一事务取得，旧归属不可改。
func TestPER0029Lock(t *testing.T) {
	ctx, c := entryDB(t)
	q := resolutionSeed(ctx, c)
	revision := int64(1)
	profile := ProfileAdoption{Tenant: 1, Person: q.From, Field: "CARD", Revision: &revision, Command: 11, At: time.Now(),
		Uses: []ProfileUse{{Work: 2, Company: "UTC", Book: 2}}}
	profile.Secret = profileSecret(ctx, c, profile)
	firstProfile(t, ctx, c, profile)
	facts, err := lockedResolution(ctx, c, q) // 重新持锁加载两方的工作、号主与期间。
	require.NoError(t, err)
	require.Equal(t, q.From, facts.From.ID)
	require.Len(t, facts.Jobs, 2)
	require.Len(t, facts.Owners, 1)
	require.Len(t, facts.Uses, 1)
	require.Len(t, facts.Bindings, 1)
	require.Len(t, facts.Profiles, 1)
	require.Len(t, facts.Retentions, 1)
	require.Equal(t, q.To, facts.Uses[0].PersonID)
	require.Equal(t, "A", facts.Owners[0].SubjectKey)
}

// TestPER0029Direction 拆回限定原来两方、原方向，已并档不能再次合并。
func TestPER0029Direction(t *testing.T) {
	ctx, c := entryDB(t)
	q := resolutionSeed(ctx, c)
	c.HcmPerPerson.UpdateOneID(q.From).SetCanonicalID(q.To).SetState("MERGED").ExecX(ctx)
	_, err := lockedResolution(ctx, c, q)
	require.ErrorIs(t, err, roles.ErrConflict)
	// 原方向不能直接用作反向拆回。
	q.Kind = "SPLIT"
	_, err = lockedResolution(ctx, c, q)
	require.ErrorIs(t, err, roles.ErrConflict)
	q.From, q.To = q.To, q.From
	_, err = lockedResolution(ctx, c, q)
	require.NoError(t, err)
	q.Tenant = 2
	_, err = lockedResolution(ctx, c, q)
	require.ErrorIs(t, err, roles.ErrForbidden)
}
