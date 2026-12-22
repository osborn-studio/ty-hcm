// 组织负责人变更策略测试使用合成数据验证纯匹配规则。
package directory

import (
	"testing"
	"time"
)

// TestOrgUXOwnerPolicyAllowsCreate 验证普通部门新增的精确字段可以命中。
func TestOrgUXOwnerPolicyAllowsCreate(t *testing.T) {
	p, q := orgPolicyFixture(), orgPolicyQueryFixture()
	assertOrgPolicyMatch(t, []orgPolicy{p}, q, true)
}

// TestOrgUXOwnerPolicyAllowsExactActions 验证允许动作及字段集合与顺序无关。
func TestOrgUXOwnerPolicyAllowsExactActions(t *testing.T) {
	cases := []struct {
		action string
		fields []string
	}{
		{"CREATE", []string{"name", "code"}},
		{"CREATE", []string{"code", "name"}},
		{"UPDATE", []string{"name"}},
		{"UPDATE", []string{"leaderId"}},
	}
	// 每个允许组合都应命中同一策略。
	for _, tc := range cases {
		p, q := orgPolicyFixture(), orgPolicyQueryFixture()
		p.Action, q.Action = tc.action, tc.action
		p.Fields, q.Fields = tc.fields, tc.fields
		assertOrgPolicyMatch(t, []orgPolicy{p}, q, true)
	}
}

// TestOrgUXOwnerPolicyAllowsReversedQueryFields 验证请求字段顺序不影响集合匹配。
func TestOrgUXOwnerPolicyAllowsReversedQueryFields(t *testing.T) {
	p, q := orgPolicyFixture(), orgPolicyQueryFixture()
	q.Fields = []string{"code", "name"}
	assertOrgPolicyMatch(t, []orgPolicy{p}, q, true)
}

// TestOrgUXOwnerPolicyRejectsActionsAndFields 验证未知动作、错误大小写及非精确字段均拒绝。
func TestOrgUXOwnerPolicyRejectsActionsAndFields(t *testing.T) {
	cases := []struct {
		action string
		fields []string
	}{
		{"create", []string{"name", "code"}}, {"DELETE", []string{"name", "code"}},
		{"CREATE", []string{"name"}}, {"CREATE", []string{"name", "code", "leaderId"}},
		{"CREATE", []string{"name", "name"}}, {"UPDATE", []string{"code"}},
		{"UPDATE", []string{"name", "leaderId"}}, {"UPDATE", []string{"leaderId", "leaderId"}},
	}
	// 策略和请求使用相同非法组合，仍不得获得授权。
	for _, tc := range cases {
		p, q := orgPolicyFixture(), orgPolicyQueryFixture()
		p.Action, q.Action = tc.action, tc.action
		p.Fields, q.Fields = tc.fields, tc.fields
		assertOrgPolicyMatch(t, []orgPolicy{p}, q, false)
	}
}

// TestOrgUXOwnerPolicyValidityHalfOpen 验证有效期为半开区间且时区按明确时刻比较。
func TestOrgUXOwnerPolicyValidityHalfOpen(t *testing.T) {
	p, q := orgPolicyFixture(), orgPolicyQueryFixture()
	zone := time.FixedZone("UTC+8", 8*60*60)
	cases := []struct {
		at   time.Time
		want bool
	}{
		{p.From, true}, {p.Until, false}, {p.From.Add(-time.Nanosecond), false},
		{time.Date(2026, 1, 2, 18, 0, 0, 0, zone), true},
		{time.Date(2026, 1, 2, 19, 0, 0, 0, zone), false},
	}
	// 每个请求只改变明确操作时刻。
	for _, tc := range cases {
		q.At = tc.at
		assertOrgPolicyMatch(t, []orgPolicy{p}, q, tc.want)
	}
}

// TestOrgUXOwnerPolicyNodeScope 验证节点本体的精确范围及显式下级范围。
func TestOrgUXOwnerPolicyNodeScope(t *testing.T) {
	cases := []struct {
		root     uint32
		children bool
		action   string
		want     bool
	}{
		{3, false, "CREATE", true}, {2, false, "CREATE", false}, {1, true, "CREATE", true},
		{3, false, "UPDATE", true}, {2, false, "UPDATE", false}, {2, true, "UPDATE", true},
		{4, true, "UPDATE", false},
	}
	// 新增路径指向父节点，更新路径指向目标节点。
	for _, tc := range cases {
		p, q := orgPolicyFixture(), orgPolicyQueryFixture()
		p.RootID, p.Children, p.Action, q.Action = tc.root, tc.children, tc.action, tc.action
		if tc.action == "UPDATE" {
			p.Fields, q.Fields = []string{"name"}, []string{"name"}
		}
		assertOrgPolicyMatch(t, []orgPolicy{p}, q, tc.want)
	}
}

// TestOrgUXOwnerPolicyApproval 验证审批回避以及人员、证据和版本齐备。
func TestOrgUXOwnerPolicyApproval(t *testing.T) {
	cases := []orgPolicyChangeCase{
		{"审批人为空", func(p *orgPolicy, q *policyQuery) { p.Approver = "" }},
		{"审批人空白", func(p *orgPolicy, q *policyQuery) { p.Approver = " " }},
		{"审批操作同人", func(p *orgPolicy, q *policyQuery) { p.Approver = q.Actor }},
		{"操作人为空", func(p *orgPolicy, q *policyQuery) { q.Actor = "" }},
		{"证据为空", func(p *orgPolicy, q *policyQuery) { p.Evidence = "" }},
		{"版本为空", func(p *orgPolicy, q *policyQuery) { p.Version = "" }},
		{"版本空白", func(p *orgPolicy, q *policyQuery) { p.Version = " " }},
	}
	// 每一项缺失或回避失败都必须拒绝。
	assertOrgPolicyChangesRejected(t, cases)
}

// TestOrgUXOwnerPolicyRejectsMalformedConfiguration 验证空配置和非法标识、区间均拒绝。
func TestOrgUXOwnerPolicyRejectsMalformedConfiguration(t *testing.T) {
	cases := []orgPolicyChangeCase{
		{"全空配置", func(p *orgPolicy, q *policyQuery) { *p = orgPolicy{} }},
		{"企业为零", func(p *orgPolicy, q *policyQuery) { p.TenantID, q.TenantID = 0, 0 }},
		{"账套为零", func(p *orgPolicy, q *policyQuery) { p.BookID, q.BookID = 0, 0 }},
		{"账套为负", func(p *orgPolicy, q *policyQuery) { p.BookID, q.BookID = -1, -1 }},
		{"起点为零", func(p *orgPolicy, q *policyQuery) { p.From = time.Time{} }},
		{"终点为零", func(p *orgPolicy, q *policyQuery) { p.Until = time.Time{} }},
		{"端点相等", func(p *orgPolicy, q *policyQuery) { p.Until = p.From }},
		{"区间倒置", func(p *orgPolicy, q *policyQuery) { p.From = p.Until.Add(time.Hour) }},
	}
	// 非法配置即使其余维度相同也不能命中。
	assertOrgPolicyChangesRejected(t, cases)
}

// TestOrgUXOwnerPolicyRejectsMalformedPath 验证空路径、零编号和重复节点均拒绝。
func TestOrgUXOwnerPolicyRejectsMalformedPath(t *testing.T) {
	cases := []orgPolicyChangeCase{
		{"路径为空", func(p *orgPolicy, q *policyQuery) { q.Path = nil }},
		{"路径含零", func(p *orgPolicy, q *policyQuery) { q.Path = []uint32{1, 0, 3} }},
		{"路径重复", func(p *orgPolicy, q *policyQuery) { q.Path = []uint32{1, 2, 2, 3} }},
	}
	assertOrgPolicyChangesRejected(t, cases)
}

// TestOrgUXOwnerPolicyUniqueMatch 验证空配置集及同范围多条命中均拒绝。
func TestOrgUXOwnerPolicyUniqueMatch(t *testing.T) {
	p, q := orgPolicyFixture(), orgPolicyQueryFixture()
	other := p
	other.Version = "v2"
	assertOrgPolicyMatch(t, []orgPolicy{p, other}, q, false)
	assertOrgPolicyMatch(t, nil, q, false)
	other.RootID = 4
	assertOrgPolicyMatch(t, []orgPolicy{p, other}, q, true)
}

// orgPolicyChangeCase 描述一次策略或请求的非法变更。
type orgPolicyChangeCase struct {
	name   string
	change func(*orgPolicy, *policyQuery)
}

// assertOrgPolicyChangesRejected 批量验证非法变更不能命中。
func assertOrgPolicyChangesRejected(t *testing.T, cases []orgPolicyChangeCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, q := orgPolicyFixture(), orgPolicyQueryFixture()
			tc.change(&p, &q)
			assertOrgPolicyMatch(t, []orgPolicy{p}, q, false)
		})
	}
}

// orgPolicyFixture 返回一条合法的组织变更审批策略。
func orgPolicyFixture() orgPolicy {
	return orgPolicy{
		Version: "v1", TenantID: 7, BookID: 9, RootID: 3,
		Action: "CREATE", Fields: []string{"name", "code"},
		From:     time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC),
		Until:    time.Date(2026, 1, 2, 11, 0, 0, 0, time.UTC),
		Approver: "person-2", Evidence: "approval-1",
	}
}

// orgPolicyQueryFixture 返回一条位于策略有效期内的合法新增请求。
func orgPolicyQueryFixture() policyQuery {
	return policyQuery{
		TenantID: 7, BookID: 9, Path: []uint32{1, 2, 3},
		Action: "CREATE", Fields: []string{"name", "code"},
		At: time.Date(2026, 1, 2, 10, 30, 0, 0, time.UTC), Actor: "person-1",
	}
}

// assertOrgPolicyMatch 统一检查命中结果及返回的策略版本。
func assertOrgPolicyMatch(t *testing.T, rows []orgPolicy, q policyQuery, want bool) {
	t.Helper()
	got, ok := matchOrgPolicy(rows, q)
	if ok != want || ok && got.Version == "" {
		t.Fatalf("matchOrgPolicy() = (%q, %v), want ok = %v", got.Version, ok, want)
	}
}
