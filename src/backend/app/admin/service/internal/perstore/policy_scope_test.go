// 开通程序只在企业根节点登记一条包含下级的主账映射。规则要按这条映射认出门店归哪个账套。
package perstore

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// scopeCase 一棵树、两个账套，映射由各用例自己登记。
type scopeCase struct {
	*mirrorFixture14           // 合成企业、账套和三家门店
	start            time.Time // 映射和组织的共同起点
}

// newScopeCase 去掉夹具逐店登记的映射，留下刚开通时的样子。
func newScopeCase(t *testing.T) *scopeCase {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未提供隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	// 规则核对要锁住引用的行，内存库不支持，只能用真实数据库。
	require.NoError(t, db.Prepare(ctx))
	f := newMirrorFixture14DB(t, db.Client)
	f.db.HcmBookOrg.Delete().ExecX(f.ctx)
	return &scopeCase{f, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}
}

// link 登记一条主账映射，可以选择是否包含下级。
func (c *scopeCase) link(book, org int64, children bool) {
	c.db.HcmBookOrg.Create().SetTenantID(1).SetBookID(book).SetOrgID(org).SetPurpose("PRIMARY").SetBusiness("HR").
		SetIncludeChildren(children).SetValidFrom(c.start).SetEvidence("合成范围").ExecX(c.ctx)
}

// check 以账套 1 的身份核对门店范围，起点当天也要能用。
func (c *scopeCase) check(units ...int64) error {
	x := policyContext{c.ctx, c.db, 1, 1}
	return x.scope(policyArea{Books: []int64{1}, Units: units, Zone: "UTC"}, c.start)
}

// TestPolicyScopeInherited 根节点登记并包含下级时，门店和根节点自己都归这个账套。
func TestPolicyScopeInherited(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 1, true)
	require.NoError(t, c.check(4001))
	require.NoError(t, c.check(1, 4001, 4002, 4003))
}

// TestPolicyScopeRootOnly 根节点的映射没有写明包含下级，就不能推到门店。
func TestPolicyScopeRootOnly(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 1, false)
	require.NoError(t, c.check(1))
	require.ErrorIs(t, c.check(4001), roles.ErrConflict)
}

// TestPolicyScopeTwoBooks 上级归账套 1，门店又单独归账套 2，归属说不清时拒绝。没有单独登记的门店不受影响。
func TestPolicyScopeTwoBooks(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 1, true)
	c.link(2, 4002, false)
	require.NoError(t, c.check(4001))
	require.ErrorIs(t, c.check(4002), roles.ErrConflict)
}

// TestPolicyScopeSameBook 上级和门店都登记到账套 1，仍然只归一个账套。
func TestPolicyScopeSameBook(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 1, true)
	c.link(1, 4001, false)
	require.NoError(t, c.check(4001))
}

// TestPolicyScopeOtherBook 门店只归别的账套时，不能拿来给本账套录规则。
func TestPolicyScopeOtherBook(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 4001, false)
	c.link(2, 1, true)
	require.ErrorIs(t, c.check(4002), roles.ErrConflict)
}

// TestPolicyScopeEnded 映射当天已经结束，或者上级已经停用，都不能再用。
func TestPolicyScopeEnded(t *testing.T) {
	c := newScopeCase(t)
	c.link(1, 1, true)
	c.db.HcmBookOrg.Update().Where(hcmbookorg.OrgID(1)).SetValidFrom(c.start.AddDate(-1, 0, 0)).SetValidUntil(c.start).ExecX(c.ctx)
	require.ErrorIs(t, c.check(4001), roles.ErrConflict)
	c.db.HcmBookOrg.Update().Where(hcmbookorg.OrgID(1)).ClearValidUntil().ExecX(c.ctx)
	c.db.HcmOrgVersion.Update().Where(hcmorgversion.OrgID(1)).SetStatus("OFF").ExecX(c.ctx)
	require.ErrorIs(t, c.check(4001), roles.ErrConflict)
}
