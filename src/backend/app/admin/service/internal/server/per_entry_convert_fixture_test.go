// 经系统入职的人办完入职以后，账号仍是入职专用。本组用例共用的账号、原单、雇佣和登录核对。
package server_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// 本组用例核对的业务记录与本人入口。
const (
	entryConvertEvent = "ENTRY_CONVERT"                   // 解除入职专用的业务记录
	entryListPath     = "enterprise-personnel-entry/list" // 我的入职列表
	myProfilePath     = "hcm/my-profile"                  // 我的资料
)

// convertCase 在待核授权夹具上，把受让员工换成经系统入职、账号仍为入职专用的人。
type convertCase struct {
	*holdCase
	access *ent.HcmPerEntryAccess // 本人入职入口，带入职专用标记
	doc    *ent.HcmPerDocket      // 对应的入职原单
}

// entryOrder 一张入职原单的当事人、公司和当前步骤。
type entryOrder struct {
	subject string // 人员键
	company string // 办理公司
	stage   string // 当前步骤，APPLIED 为已办完
}

// bookViewer 直接读写隔离库时使用的系统身份，并同时取得账套编号。
func (c *holdCase) bookViewer(t *testing.T) (*ent.Client, *ent.HcmBook) {
	t.Helper()
	return c.db.Client, c.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
}

// newConvertCase 已办完入职并在职一天，账号仍带入职专用标记，还没有任何授权。
func newConvertCase(t *testing.T) *convertCase {
	t.Helper()
	c := convertOn(t, newHoldCase(t), entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
	c.hire(t, holdWork{person: "m2", company: "co1", from: -1})
	return c
}

// convertOn 给已有账号补一张入职原单和对应的专用入口，不含雇佣。
func convertOn(t *testing.T, h *holdCase, o entryOrder) *convertCase {
	t.Helper()
	c := &convertCase{holdCase: h}
	c.doc = c.order(t, o)
	c.access = c.enter(t, c.doc, "WRITABLE")
	return c
}

// order 合成一张入职原单，正式单据的登记和审批不在本组核对范围内。
func (c *holdCase) order(t *testing.T, o entryOrder) *ent.HcmPerDocket {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := c.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	rev := c.origin(t, tx, fmt.Sprint("entry-", tx.HcmPerDocket.Query().CountX(ctx)+1))
	org := int64(tx.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx))
	row := tx.HcmPerDocket.Create().SetTenantID(rev.TenantID).SetBookID(rev.BookID).SetCaseID(rev.CaseID).SetRootCaseID(rev.CaseID).
		SetRevisionID(rev.ID).SetKind("ENTRY").SetSubjectKey(o.subject).SetCompanyKey(o.company).SetOrgID(org).
		SetOwnerMember(rev.OwnerMemberID).SetOwnerBindingID(rev.OwnerBindingID).SetStage(o.stage).SetFillMode("SELF").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).SaveX(ctx)
	// 提交后才能被其他连接读到。
	require.NoError(t, tx.Commit())
	return row.Unwrap()
}

// enter 按当前账号代次建立本人入口，与激活时写入的内容相同。
func (c *holdCase) enter(t *testing.T, d *ent.HcmPerDocket, state string) *ent.HcmPerEntryAccess {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, book := c.bookViewer(t)
	b := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(c.user)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	a := sourceActor(t, c.fixture, c.user)
	reg := db.HcmPerRegistration.Create().SetTenantID(d.TenantID).SetRegKey(fmt.Sprint("reg-", d.CaseID)).SetSubjectKey(d.SubjectKey).
		SetCompanyKey(d.CompanyKey).SetIssueBookID(d.BookID).SetIssuerMember(d.OwnerMember).SetScopeDigest(strings.Repeat("c", 64)).
		SetBodyDigest(strings.Repeat("d", 64)).SetVerifiedRef("verified-entry").SetCaseID(d.CaseID).SetState("VERIFIED").SaveX(ctx)
	// 代次与账号当前代次一致，入口才算有效。
	return db.HcmPerEntryAccess.Create().SetTenantID(book.TenantID).SetBookID(book.ID).SetCaseID(d.CaseID).SetRegistrationID(reg.ID).
		SetUserID(int64(c.user)).SetMemberID(int64(a.MembershipID)).SetBindingID(b.ID).SetEpoch(a.Epoch).
		SetDedicated(true).SetState(state).SaveX(ctx)
}

// dedicated 读取入口当前是否仍为入职专用。
func (c *convertCase) dedicated(t *testing.T) bool {
	t.Helper()
	return c.db.Client.HcmPerEntryAccess.GetX(viewer.NewSystemViewerContext(t.Context()), c.access.ID).Dedicated
}

// converted 读取解除入职专用的全部业务记录。
func (c *holdCase) converted(t *testing.T) []*ent.HcmEvent {
	t.Helper()
	return c.db.Client.HcmEvent.Query().Where(hcmevent.EventCode(entryConvertEvent)).Order(ent.Asc(hcmevent.FieldID)).
		AllX(viewer.NewSystemViewerContext(t.Context()))
}

// unchanged 账号仍为入职专用，没有业务记录，重新登录后业务页面全部拒绝。
func (c *convertCase) unchanged(t *testing.T) {
	t.Helper()
	require.True(t, c.dedicated(t), "不该解除的入职专用被解除了")
	require.Empty(t, c.converted(t))
	closedEntry(t, c.worker(t))
}

// opened 已解除入职专用并只有一条业务记录，旧登录不能再用，重新登录可以进入业务页面。
func (c *convertCase) opened(t *testing.T, old *fixture) *fixture {
	t.Helper()
	require.False(t, c.dedicated(t), "授权已生效，账号仍是入职专用")
	require.Len(t, c.converted(t), 1)
	retiredEntry(t, old)
	return c.worker(t)
}

// closedEntry 入职专用的登录只能看自己的入职单，业务页面、账套和权限码一律拒绝。
func closedEntry(t *testing.T, f *fixture) {
	t.Helper()
	require.Equal(t, "1", f.call(t, entryListPath, object{"page": 1, "pageSize": 20}, 200)["total"])
	for _, path := range []string{"books", "routes", "perm-codes", allocationMine, accessRoot + "mine"} {
		f.call(t, path, nil, 401)
	}
}

// retiredEntry 解除以后，原来的入职专用登录既不能进业务页面，也不能再看入职单和本人资料。
func retiredEntry(t *testing.T, f *fixture) {
	t.Helper()
	f.call(t, entryListPath, object{"page": 1, "pageSize": 20}, 401)
	for _, path := range []string{"me", "books", "routes", allocationMine, myProfilePath} {
		f.call(t, path, nil, 401)
	}
}
