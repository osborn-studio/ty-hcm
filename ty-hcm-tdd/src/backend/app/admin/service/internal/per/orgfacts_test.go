// 人事值与组织实际汇总共用核准份额精度。样本不含客户数据。
package per_test

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERValuesOrgFacts 单条已核任职的实际统计应保留人头和精确份额。
func TestPERValuesOrgFacts(t *testing.T) {
	// 非浮点精度边界和最小非零值都必须按实际数值汇总。
	for _, raw := range []string{"0", "0.00000001", "999999999999.99999999", "99999999999999999999"} {
		qty, err := per.Quantity(raw)
		if err != nil || qty != raw {
			t.Fatalf("合法份额 %q 原文损失，返回 %q, %v", raw, qty, err)
		}
		// 不依赖值校验自身的计算，按现有组织汇总接口回读。
		got, err := sumQuantity(qty)
		if err != nil || got.Pending || got.People != 1 || len(got.Periods) != 1 || got.Periods[0].Value != raw {
			t.Fatalf("份额 %q 统计错误，结果 %+v, %v", raw, got, err)
		}
	}
}

// sumQuantity 账套内一个人仅有一段已批准的主职。
func sumQuantity(value string) (orgfacts.Summary, error) {
	day := orgfacts.Period{From: "2028-02-29", Until: "2028-03-01"}
	scope := orgfacts.Scope{TenantID: 1, BookID: 17, OrgIDs: []uint32{21}, Period: day}
	// 不借用 Holo 登录账号作为人员或雇佣。
	job := orgfacts.Assignment{
		TenantID: 1, BookID: 17, OrgID: 21, Period: day, Segment: "A", Revision: 1, Evidence: "approved",
		Kind: "PRIMARY", Person: "P-1", Employment: "E-1", Employer: "company", Share: "fixed", FTE: value,
	}
	return orgfacts.Summarize(scope, []orgfacts.Assignment{job})
}

// TestPERValuesOrgFactsRejected 缺量待核与非法精度的拒绝原因和原计算保持一致。
func TestPERValuesOrgFactsRejected(t *testing.T) {
	for _, raw := range []string{"", "0.000000001", "9999999999999.99999999", "100000000000000000000", "0.000000000", "01", "1e-8", "+1", "-1"} {
		want := orgfacts.ErrInvalid
		// 缺量需要补核，不允许补零后继续。
		if raw == "" {
			want = orgfacts.ErrMissing
		}
		got, err := per.Quantity(raw)
		_, calcErr := sumQuantity(raw)
		if got != "" || !errors.Is(err, want) || !errors.Is(calcErr, want) {
			t.Fatalf("输入 %q，意外保留 %q，人事 %v，组织 %v，应为 %v", raw, got, err, calcErr, want)
		}
	}
}
