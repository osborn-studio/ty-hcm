// 调动从新段首日接续，组织反查不能漏掉已预约段。
package per

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPERTransferSpan 跨闰日和开放期间使用同一半开规则。
func TestPERTransferSpan(t *testing.T) {
	for _, end := range []string{"", "2028-03-01"} {
		p := orgfacts.Period{From: "2028-02-01", Until: end}
		a, b, err := SplitTransfer(p, "2028-02-16")
		if err != nil || a.From != p.From || a.Until != "2028-02-16" || b.From != a.Until || b.Until != end {
			t.Fatal("切段断档或重叠", a, b, err)
		}
	}
}

// TestPERTransferReject 首日、末端、非法公历日不得产生零长度段。
func TestPERTransferReject(t *testing.T) {
	p := orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}
	for _, day := range []string{"2028-02-01", "2028-03-01", "2027-12-31", "2028-03-05"} {
		if _, _, err := SplitTransfer(p, day); !errors.Is(err, roles.ErrConflict) {
			t.Fatal("越界", day)
		}
	}
	for _, day := range []string{"", "2028-02-30", "2028-2-10", "0000-01-01"} {
		if _, _, err := SplitTransfer(p, day); !errors.Is(err, roles.ErrInvalid) {
			t.Fatal("非法日", day)
		}
	}
}

// TestPERTransferOrgImpact 原店已截止不阻断，当前与未来均需反查。
func TestPERTransferOrgImpact(t *testing.T) {
	day := "2028-02-16"
	for _, p := range []orgfacts.Period{{From: "2028-02-01", Until: day}, {From: day}, {From: "2028-02-25"}, {From: "2028-01-01"}} {
		hit, err := TransferAffected(p, day)
		if err != nil || hit != (p.Until == "") {
			t.Fatal("错误的组织影响期间", p)
		}
	}
	if _, err := TransferAffected(orgfacts.Period{From: day, Until: day}, day); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("错误的空区间")
	}
}
