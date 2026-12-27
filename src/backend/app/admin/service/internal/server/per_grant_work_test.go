// 从两次真实入职取得同一原账号的两份工作，只通过平台授权事务登记工作来源。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// TestPERGrantWork 同一人跨两家公司建档不加权，原授权有两份来源时按每份单独判断截止。
func TestPERGrantWork(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	require.Equal(t, first.PersonID, second.PersonID)
	require.NotEqual(t, first.ID, second.ID)
	db, ctx := x.db.Client, x.ctx
	require.Zero(t, db.HcmDirectGrant.Query().Where(d.BindingID(x.prior.owner.Binding)).CountX(ctx))
	require.Zero(t, db.HcmPerGrantBasis.Query().Where(b.BindingID(x.prior.owner.Binding)).CountX(ctx))
	// 平台确认前不得自动认领在职工作的任意子集。
	row := x.workGrant(t, first.ID, second.ID)
	x.readExitLink(t, first, row)
	x.readExitLink(t, second, row)
	at, err := orgclock.Start(first.ValidFrom.AddDate(0, 0, 1).Format(time.DateOnly), x.book.TimeZone)
	require.NoError(t, err)
	x.checkTwoCuts(t, row, at)
}

// workGrant 授予的命令和两份工作都必须回到原账套的同一笔直授。
func (x *formal0037) workGrant(t *testing.T, first, second int64) *ent.HcmDirectGrant {
	t.Helper()
	q := directRequest(t, x.fixture, x.prior.owner.User, "GRANT")
	q["itemId"] = "per.roster"
	a := directApproval(t, x.fixture, q)
	a["independent"], a["jobs"] = false, []int64{first, second}
	grantDocument(t, a)
	directCommit(t, x.fixture, q)
	db, ctx := x.db.Client, x.ctx
	row := db.HcmDirectGrant.Query().Where(d.BindingID(x.prior.owner.Binding)).OnlyX(ctx)
	require.Equal(t, 2, db.HcmPerAccessLink.Query().Where(l.GrantRowID(row.ID), l.Kind("DIRECT_GRANT")).CountX(ctx))
	return row
}

// readExitLink 按离职侧 loadSources 的实际检索条件回读，核实每条同账套命令和原件。
func (x *formal0037) readExitLink(t *testing.T, j *ent.HcmPerEmployment, row *ent.HcmDirectGrant) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	link := db.HcmPerAccessLink.Query().Where(l.TenantID(j.TenantID), l.EmploymentID(j.ID), l.EndedAtIsNil()).OnlyX(ctx)
	require.Equal(t, row.BookID, link.BookID)
	require.Equal(t, row.ID, link.GrantRowID)
	require.Equal(t, "DIRECT_GRANT", link.Kind)
	cmd := db.HcmCommand.GetX(ctx, link.CommandID)
	require.Equal(t, "DIRECT_CHANGE", cmd.ActionCode)
	require.Equal(t, row.BookID, *cmd.BookID)
	// 工作键使用不可重复利用的雇佣主键。
	v := db.HcmPerGrantBasis.Query().Where(b.AccessLinkID(link.ID)).OnlyX(ctx)
	require.Equal(t, fmt.Sprintf("DIRECT_GRANT.%d", j.ID), v.SourceKey)
	require.Equal(t, row.BindingID, v.BindingID)
	require.Equal(t, link.ProofRef, v.ProofRef)
	require.Equal(t, "WORK", v.State)
}

// checkTwoCuts 截止先于清退任务，第一份结束后仍有权限，第二份结束后原件尚在也要拒绝。
func (x *formal0037) checkTwoCuts(t *testing.T, row *ent.HcmDirectGrant, at time.Time) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	jobs := db.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(x.prior.person.ID)).AllX(ctx)
	owned := make(map[string]*ent.HcmPerEmployment)
	for _, j := range jobs {
		owned[j.EmployerKey] = j
	}
	require.Len(t, owned, 2)
	// 一笔原件在两份工作上各写一条来源；停一份只应影响该份。
	open := db.HcmPerAccessLink.Query().Where(l.GrantRowID(row.ID), l.EndedAtIsNil()).CountX(ctx)
	require.Equal(t, 2, open)
	x.grantRight(t, time.Now(), 1)
	x.workCut(t, owned["co1"], at)
	x.grantRight(t, at, 1)
	// 第一份截止只撤该份来源，原件仍由第二份工作支撑。
	require.Nil(t, db.HcmDirectGrant.GetX(ctx, row.ID).RevokedAt)
	// 同一事务口径对比早一瞬及下一刻，不依赖系统或会话时区。
	x.workCut(t, owned["co2"], at)
	x.grantRight(t, at.Add(-time.Second), 1)
	x.grantRight(t, at, 0)
	require.Nil(t, db.HcmDirectGrant.GetX(ctx, row.ID).RevokedAt)
}

// workCut 模拟上游已核离职送达实际截止，原平台链接暂不清退。
func (x *formal0037) workCut(t *testing.T, j *ent.HcmPerEmployment, at time.Time) {
	t.Helper()
	x.db.Client.HcmPerExitCurrent.Create().SetTenantID(j.TenantID).SetBookID(j.OriginBookID).SetEmploymentID(j.ID).
		SetRevisionID(j.RevisionID).SetApprovalID(j.RevisionID).SetLastDay(j.ValidFrom).SetSubmitBindingID(x.prior.owner.Binding).
		SetCutoffEpoch(1).SetState("PENDING").SetCutAt(at).SetCutKey(fmt.Sprintf("cut-%d", j.ID)).ExecX(x.ctx)
}

// grantRight 使用实时核权读取，禁止把另一个人的工作作为依据。
func (x *formal0037) grantRight(t *testing.T, at time.Time, count int) {
	t.Helper()
	o := x.prior.owner
	epoch := x.db.Client.HcmAccountEpoch.GetX(x.ctx, int64(o.User))
	key := scopeproof.Key{TenantID: 1, BookID: x.book.ID, UserID: o.User, MembershipID: o.Member, Epoch: epoch.Version, At: at}
	rows, err := scopeproof.Current(x.ctx, x.db.Client, key)
	require.NoError(t, err)
	require.Len(t, rows, count)
}
