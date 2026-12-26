// 只有已确认的手工用工安排经本次权限锁核准后才可开户和发单。
package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// issueFixture 已有登记号，核验阶段带出真实账号和目录。
type issueFixture struct {
	scope IssueScope // 锁内核准结果
	tx    *ent.Tx    // 接收事务
	err   error      // 核权拒绝
}

// LockIssue 返回已核准的组织和登记。
func (f *issueFixture) LockIssue(_ context.Context, tx *ent.Tx, _ ManualEntry) (IssueScope, error) {
	f.tx = tx
	return f.scope, f.err
}

// SealIssue 未授权路径绝不应触达资料端。
func (f *issueFixture) SealIssue(context.Context, *ent.Tx, int64, IssuedTerms) (data.EntryRefs, error) {
	return data.EntryRefs{}, roles.ErrForbidden
}

// manualIssue 合成登记选择及合法的用工安排。
func manualIssue() (*issueFixture, ManualEntry) {
	a := data.EntryRegistration{Company: "A", Key: "reg"}
	cat := per.EntryCatalog{Company: "A", Store: 2, Position: "p1", PayGroup: "m", Department: "d", Worksite: "loc", Unit: "元/月", Currency: "CNY", Eligible: []string{"sup"}}
	q := ManualEntry{RequestID: "r-1", Registration: "reg", Confirmed: true, Mode: "SELF", Terms: per.EntryTerms{Company: "A", Store: 2, Position: "p1", PayGroup: "m",
		Start: "2028-02-29", NoProbation: true, Employment: "FULL", Amount: "19.90", Seat: "COUNT", Supervisor: "sup"}}
	return &issueFixture{scope: IssueScope{Issue: data.EntryIssue{Registration: a, Store: 2}, Catalog: cat}}, q
}

// TestPER0034Manual 同一发单入口校验本人、代录及授权范围。
func TestPER0034Manual(t *testing.T) {
	f, q := manualIssue()
	plan, err := q.resolve(f.scope)
	require.NoError(t, err)
	require.Equal(t, "19.90", plan.Offer.Amount)
	require.Equal(t, "元/月", plan.Offer.Unit)
	q.Mode = "PROXY"
	_, err = q.resolve(f.scope)
	require.Error(t, err)
	// 其他代录原因必须补充说明，进入密封前规范化。
	q.Proxy = ProxyReason{Kind: "OTHER", Detail: " 现场协助 "}
	plan, err = q.resolve(f.scope)
	require.NoError(t, err)
	require.Equal(t, "现场协助", plan.Proxy.Detail)
	q.Mode = "SELF"
	_, err = q.resolve(f.scope)
	require.Error(t, err)
}

// TestPER0034IssueGuard 拒绝藏入不同登记、未确认、错误版本或超限请求号。
func TestPER0034IssueGuard(t *testing.T) {
	f, q := manualIssue()
	s := IssueService{Port: f}
	tx := &ent.Tx{}
	for _, edit := range []func(*ManualEntry){
		func(v *ManualEntry) { v.Confirmed = false }, func(v *ManualEntry) { v.RequestID = "x " }, func(v *ManualEntry) { v.RequestID = strings.Repeat("1", 129) },
		func(v *ManualEntry) { v.Registration = "another" }, func(v *ManualEntry) { v.Mode = "UNKNOWN" }, func(v *ManualEntry) { v.Terms.Supervisor = "" },
		func(v *ManualEntry) { v.Draft.Revision = 7 }, func(v *ManualEntry) { v.Terms.Company = "B" },
	} {
		bad := q
		edit(&bad)
		_, err := s.Issue(t.Context(), tx, bad)
		require.Error(t, err)
	}
	// 合法输入仍以真实授权结论为准。
	f.err = roles.ErrForbidden
	_, err := s.Issue(t.Context(), tx, q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Same(t, tx, f.tx)
}
