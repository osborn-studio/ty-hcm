// 公司工号只使用合成的号段、名册及双核证据。
package perstore

import (
	"strings"
	"testing"
)

// companyReview 构造公司无存量时已核准的号段。
func companyReview() StaffSeriesReview {
	return StaffSeriesReview{Rule: NumberRule{TenantID: 1, PolicyID: 31, Series: "STAFF-J", Prefix: "j", Width: 5},
		Company: "company-j", PreparedBy: "config", CheckedBy: "reviewer", Complete: true}
}

// TestPER0030Prefix 首次从一开始，公司间不共享最大值且按大写判重。
func TestPER0030Prefix(t *testing.T) {
	r := companyReview()
	rule, err := r.Check(nil)
	if err != nil || rule.Prefix != "J" {
		t.Fatalf("简称未归一 %v", err)
	}
	// 大小写、空白、全角、非 ASCII 及过长前缀均不能绕过限制。
	for _, bad := range []string{"", "A-", " J", "J0", "ａ", "ı", "ſ", strings.Repeat("A", 60)} {
		r.Rule.Prefix = bad
		if _, err = r.Check(nil); err == nil {
			t.Errorf("放过非法简称 %q", bad)
		}
	}
	// 满长合法。
	r.Rule.Prefix = strings.Repeat("b", 59)
	if _, err = r.Check(nil); err != nil {
		t.Fatal(err)
	}
}

// TestPER0030Review 号段审核不能忽略离职旧册、缩小旧最大值或由同人核准。
func TestPER0030Review(t *testing.T) {
	r := companyReview()
	r.History = []string{"0007", "J00042", "A00099"}
	r.VerifiedMax = 42
	if _, err := r.Check(map[string]string{"company-y": "Y"}); err != nil {
		t.Fatal(err)
	}
	// 换版也不能抢用另一公司的简称。
	if _, err := r.Check(map[string]string{"company-y": "J"}); err == nil {
		t.Fatal("简称重复")
	}
	checkRejectedSeries(t, r)
}

// checkRejectedSeries 逐项破坏核准条件，原样本保持不变。
func checkRejectedSeries(t *testing.T, r StaffSeriesReview) {
	t.Helper()
	for _, change := range []func(*StaffSeriesReview){
		func(s *StaffSeriesReview) { s.CheckedBy = s.PreparedBy }, func(s *StaffSeriesReview) { s.Complete = false },
		func(s *StaffSeriesReview) { s.VerifiedMax = 41 }, func(s *StaffSeriesReview) { s.VerifiedMax = 100000 },
		func(s *StaffSeriesReview) { s.Rule.Width = 6 }, func(s *StaffSeriesReview) { s.PreviousMax = 43 },
	} {
		copyReview := r
		change(&copyReview)
		if _, err := copyReview.Check(nil); err == nil {
			t.Fatal("未经核准或流水倒退")
		}
	}
}
