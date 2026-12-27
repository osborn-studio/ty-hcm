// PostgreSQL 独立模式内验证号段从核准最大值起步，永久号计数器不得挪用。
package data

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// testSeries 仅创建已由两个独立身份确认的合成政策。
func testSeries(t *testing.T, c *ent.Client, company string, maximum int32) SeriesApproval {
	t.Helper()
	return createTestSeries(t, c, company, seriesSpec{company, maximum})
}

// seriesSpec 核准简称可以与公司键不同。
type seriesSpec struct {
	prefix  string // 受控简称
	maximum int32  // 核准最大
}

// seriesWithPrefix 为争同一简称的不同公司分别核准政策。
func seriesWithPrefix(t *testing.T, c *ent.Client, company, prefix string) SeriesApproval {
	t.Helper()
	return createTestSeries(t, c, company, seriesSpec{prefix, 0})
}

// createTestSeries 生成测试声明，不改变落库政策。
func createTestSeries(t *testing.T, c *ent.Client, company string, approval seriesSpec) SeriesApproval {
	t.Helper()
	key := "staff-no-" + company
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	spec, err := json.Marshal(map[string]any{"seriesKey": key, "prefix": approval.prefix, "companyKey": company, "width": 5})
	if err != nil {
		t.Fatal(err)
	}
	// 核准证据与号段同企业且两人绑定不同。
	policy, err := c.HcmPerPolicy.Create().SetTenantID(1).SetKind("NUMBER").SetPolicyKey(key).
		SetValidFrom(at).SetRevisionNo(1).SetApprovalRef("proof").SetDigest(strings.Repeat("a", 64)).SetSpec(spec).
		SetMakerBindingID(21).SetCheckerBindingID(22).SetState("CONFIRMED").SetDecisionAt(at).Save(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rule := perstore.NumberRule{TenantID: 1, PolicyID: policy.ID, Series: key, Prefix: strings.ToLower(approval.prefix), Width: 5}
	review := perstore.StaffSeriesReview{Company: company, Rule: rule, PreparedBy: "maker", CheckedBy: "checker", Complete: true, VerifiedMax: approval.maximum}
	return SeriesApproval{Zone: "Asia/Shanghai", Review: review, Revision: policy.ID, CheckedAt: at}
}

// startSeries 用外层事务一并提交公司号段和计数器。
func startSeries(t *testing.T, c *ent.Client, q SeriesApproval) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		return OpenStaffSeries(t.Context(), tx, q)
	})
}

// TestPER0031Open 未核、错公司及重复建序列拒绝，两个公司从各自最大值开始。
func TestPER0031Open(t *testing.T) {
	c := staffDatabase(t)
	req := testSeries(t, c, "J", 42)
	bad := req
	bad.Review.CheckedBy = bad.Review.PreparedBy
	if startSeries(t, c, bad) == nil {
		t.Fatal("同人核准建号段")
	}
	// 持有效核准也不能换目标公司。
	bad = req
	bad.Review.Company = "Y"
	if startSeries(t, c, bad) == nil {
		t.Fatal("另一公司借用政策")
	}
	checkOpened(t, c, req)
}

// checkOpened 首次写入后不可重开。
func checkOpened(t *testing.T, c *ent.Client, req SeriesApproval) {
	t.Helper()
	if err := startSeries(t, c, req); err != nil {
		t.Fatal(err)
	}
	if startSeries(t, c, req) == nil {
		t.Fatal("重复建序列")
	}
	if err := startSeries(t, c, testSeries(t, c, "Y", 0)); err != nil {
		t.Fatal(err)
	}
	checkCounters(t, c)
}

// checkCounters 回读两个公司各自下一号。
func checkCounters(t *testing.T, c *ent.Client) {
	t.Helper()
	counters, err := c.HcmPerCounter.Query().All(t.Context())
	if err != nil || len(counters) != 2 {
		t.Fatal("建号段未分账", err)
	}
	got := make(map[string]int64)
	for _, counter := range counters {
		got[counter.SeriesKey] = counter.NextValue
	}
	if got["staff-no-J"] != 43 || got["staff-no-Y"] != 1 {
		t.Fatal(got)
	}
}
