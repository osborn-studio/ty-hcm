// 入职和调动按同一政策选择责任版。发布、换版和读取使用真实配置身份及数据库。
package server_test

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// dutyBody44 单中心原件按核准精度登记完整分摊比例。
func dutyBody44(company string) object {
	return object{"group": "pay2", "payor": company, "currency": "CNY", "operator": "op1", "legal": company, "declarant": "dec1",
		"calendar": "cal", "worksite": "S1", "status": "REGULAR", "center": "center1", "ratio": "1.00000000"}
}

// TestPER0044DutyRelease 另一业务键不能重复发布同一门店的核算责任。责任升版后工资组合必须显式跟进。
func TestPER0044DutyRelease(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	draft := a.publication11(t, "APPROVAL", "DUTY", dutyBody44("co1"))
	draft.Draft.Key = "duty-a"
	duty := a.publish11(t, draft, 0)
	pay := a.publication11(t, "APPROVAL", "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	payroll := a.publish11(t, pay, 0)
	a.checkDuty44(t, duty, payroll)
	// 独立双人核对也不能将有效组合挂到另一责任编号。
	draft.Request, draft.Draft.Key = rand.Text(), "duty-b"
	id := configTwice11(t, configActor11(t, a.reader), draft)
	configDenied11(t, configActor11(t, a.checker), policyDecision11(t, a, id, 0))
	// 原版到二月首日收口，升版当天不能用旧组合。
	draft.Request, draft.Draft.Key, draft.Draft.Revision, draft.Draft.From = rand.Text(), "duty-a", 2, "2028-02-01"
	a.publish11(t, draft, duty)
	a.staleDuty44(t)
}

// checkDuty44 自动择组和指定工资组合必须使用同一原件，错误门店或组别不能借用。
func (a *approvalEnv) checkDuty44(t *testing.T, duty, payroll int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	q := perstore.Lookup{Tenant: a.book.TenantID, Book: a.book.ID, Store: "4001", Day: time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)}
	r := perstore.DutyRequest{Company: "co1", Group: "pay2"}
	for _, key := range []string{"", "rule-PAYROLL"} {
		r.PayrollKey = key
		p, err := q.Duty(ctx, a.db.Client, r)
		ensure(t, err)
		if p.Duty.ID != duty || p.Payroll.ID != payroll || p.Calendar != "cal" || p.Center != "center1" || p.Unit != "MONTH" {
			t.Fatal("未取到核准的责任版或工资组合")
		}
	}
	// 不能用合格的原号跳过组织限制。
	q.Store = "4002"
	if _, err := q.Duty(ctx, a.db.Client, r); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("门店不符仍读到责任资料")
	}
}

// staleDuty44 旧组合的责任版不能越过闭开边界，前一日仍按前版。
func (a *approvalEnv) staleDuty44(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	q := perstore.Lookup{Tenant: a.book.TenantID, Book: a.book.ID, Store: "4001", Day: time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)}
	r := perstore.DutyRequest{Company: "co1", Group: "pay2"}
	if _, err := q.Duty(ctx, a.db.Client, r); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("工资组合未显式核对新版")
	}
	q.Day = q.Day.AddDate(0, 0, -1)
	p, err := q.Duty(ctx, a.db.Client, r)
	ensure(t, err)
	if p.Duty.RevisionNo != 1 {
		t.Fatal("新版覆盖历史")
	}
}

// TestPER0044DutyEntry 未受理入职登记允许补齐算薪资料，其他政策仍须拦截。
func TestPER0044DutyEntry(t *testing.T) {
	a := ruleOffice11(t)
	a.completeEntry(t, true)
	docket0015(t, a, "entry", "registration")
	draft := a.publication11(t, "APPROVAL", "DUTY", dutyBody44("co1"))
	draft.Draft.Key = "duty-a"
	duty := a.publish11(t, draft, 0)
	pay := a.publication11(t, "APPROVAL", "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	payroll := a.publish11(t, pay, 0)
	a.checkDuty44(t, duty, payroll)
	// 其他类型仍执行原单保护，不能把补算薪配置当成放宽组织或期间锁。
	id := configTwice11(t, configActor11(t, a.reader), lockDraft11(t, a))
	configDenied11(t, configActor11(t, a.checker), policyDecision11(t, a, id, 0))
}
