// 名册工资签发只能核当时实际可见的工作日，跨账和跨月不能混用逐日交接。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0065ReissueScope 改动后须对回同一账套的原签发月，变动影响到的日期单独标出。
func TestPER0065ReissueScope(t *testing.T) {
	p := monthWork()
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: p.Tenant}, BookID: p.Book, EmploymentID: p.Job, Zone: p.Zone, Period: orgfacts.Period{From: "2028-02-29", Until: "2028-03-01"}}
	original, err := p.adoptedSlices(q)
	if err != nil || len(original) != 1 {
		t.Fatal("没有核对闰日", err)
	}
	// 原月预检不受下一月、另一个雇佣或另一本账套影响。
	bad := []data.FollowupRequest{q, q, q, q, q}
	bad[0].EmploymentID++
	bad[1].Period = orgfacts.Period{From: "2028-03-01", Until: "2028-03-02"}
	bad[2].BookID++
	bad[3].Zone = "UTC"
	bad[4].Source.TenantID++
	for i, v := range bad {
		if _, err := p.adoptedSlices(v); err == nil {
			t.Fatal("接受其他范围", i)
		}
	}
}

// TestPER0065ReissueDelta 同一受控引用下，真实工资原件有变化仍必须交更正。
func TestPER0065ReissueDelta(t *testing.T) {
	p, now := monthWork(), monthWork()
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: p.Tenant}, BookID: p.Book, EmploymentID: p.Job, Zone: p.Zone, Period: orgfacts.Period{From: "2028-02-26", Until: "2028-02-27"}}
	c := payrollSigning{months: []PayrollMonth{p}}
	if diff, err := c.changedDay(q, now); err != nil || diff {
		t.Fatal("同版误判", err)
	}
	// 工资核准依据变化，不得继续重发旧片。
	now.Axes[3].Digest = orgDigest("changed")
	if diff, err := c.changedDay(q, now); err != nil || !diff {
		t.Fatal("更正未识别", err)
	}
	c.months = append(c.months, p)
	if _, err := c.changedDay(q, now); err == nil {
		t.Fatal("冲突依据未拒绝")
	}
}
