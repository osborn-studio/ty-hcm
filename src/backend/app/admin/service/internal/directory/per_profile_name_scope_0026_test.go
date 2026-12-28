// 资料更正全范围核对只认一份涵盖关联门店的同名核对资格。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// TestPER0026ProfileNameScope 两店同一授权即使没有入职录入权也可核对，不可拼接其他授权。
func TestPER0026ProfileNameScope(t *testing.T) {
	ticket, m := profileNameTicket26()
	d := ticket.owners.docket
	op := &perstore.Takeover{Docket: d, Stores: []int64{4001}}
	require.NoError(t, includeProfileStores(op, []ProfileWork{{Store: "4001"}, {Store: "4002"}}))
	require.Equal(t, []int64{4001, 4002}, op.Stores)
	ticket.nameReviewers(op, nil)
	require.Len(t, op.Reviewers, 1)
	// 撤掉一店并保留另一来源的授权也不构成覆盖。
	op.Reviewers = nil
	m.Rows[1].AssignmentID++
	ticket.nameReviewers(op, nil)
	require.Empty(t, op.Reviewers)
	m.Rows = m.Rows[:1]
	ticket.nameReviewers(op, nil)
	require.Empty(t, op.Reviewers)
}

// profileNameTicket26 同一分配有两个门店的同名核对叶子，无入职录入许可。
func profileNameTicket26() (*approvalTicket, *scopeproof.Colleague) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	day := now.Format(time.DateOnly)
	m := &scopeproof.Colleague{MembershipID: 7, BindingID: 8, Person: "checker"}
	a := scopeproof.Row{BookID: 1, AssignmentID: 4, RoleID: 5, GrantID: 6, ItemID: "check", ObjectID: "a", Kind: "STORE", Key: "4001", Until: now.Add(time.Hour), First: day, Last: day}
	b := a
	b.ObjectID, b.Key = "b", "4002"
	m.Rows = []scopeproof.Row{a, b}
	// 目录中的对象稳定键分别指向两家门店。
	x := &workSession{}
	x.Now, x.Actor.TenantID, x.Actor.BookID = now, 1, 1
	x.team = scopeproof.Team{Book: &ent.HcmBook{TimeZone: "UTC"}, Members: map[uint32]*scopeproof.Colleague{7: m}}
	x.team.Catalog.Items = []scopecatalog.Item{profileNameItem26()}
	d := &ent.HcmPerDocket{Kind: "IDENTITY", OrgID: 4001, SubjectKey: "employee"}
	t := &approvalTicket{ticket: &ticket{workSession: x}, owners: &caseOwners{docket: d}}
	t.body.entryPayload = entryPayload{Owner: "maker", Store: "4001", Object: "a", Data: &api.PersonnelDraftData{ArrivalDate: &day}}
	return t, m
}

// profileNameItem26 必看三项由独立核对目录提供。
func profileNameItem26() scopecatalog.Item {
	fields := map[string][]string{"name": {"read"}, "identity.number": {"read"}, "identity.photo": {"original"}}
	return scopecatalog.Item{ID: "check", Resource: "personnel", Action: "checkName", Profile: &scopecatalog.Profile{Node: "name", Flow: "review", States: []string{"VERIFY"}, Fields: fields},
		Objects: []scopecatalog.Object{{Kind: "STORE", Key: "4001", ID: "a"}, {Kind: "STORE", Key: "4002", ID: "b"}}}
}
