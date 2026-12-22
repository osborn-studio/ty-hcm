// 雇佣属性区间仅使用合成行验证纯函数，不触达数据库。
package perstore

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPERTermsPreviousProbation 验证开放试用段可在后续生效日接续为正式状态。
func TestPERTermsPreviousProbation(t *testing.T) {
	previous := &ent.HcmPerTerm{
		TenantID: 1, EmploymentID: 2, Axis: "STATUS", ValueKey: "PROBATION",
		ValidFrom: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	window := TermWindow{Tenant: 1, Employment: 2, Axis: "STATUS", Value: "REGULAR", Day: "2026-12-21"}
	got, err := window.Previous([]*ent.HcmPerTerm{previous})
	// 成功判定必须返回原试用行，由调用方负责后续事务写入。
	if err != nil || got != previous {
		t.Fatalf("Previous 得 (%p, %v)，望 (%p, nil)", got, err, previous)
	}
}

// perTermsRequestCase 描述一项非法请求改动。
type perTermsRequestCase struct {
	name   string            // 场景名称
	change func(*TermWindow) // 对合法请求的单项改动
}

// perTermsCurrent 返回生效日前开始的开放试用行。
func perTermsCurrent() *ent.HcmPerTerm {
	return &ent.HcmPerTerm{
		TenantID: 1, EmploymentID: 2, Axis: "STATUS", ValueKey: "PROBATION",
		ValidFrom: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
}

// perTermsInvalidRequests 提供非法标识、未知轴及无效公历日。
func perTermsInvalidRequests() []perTermsRequestCase {
	return []perTermsRequestCase{
		{"企业为零", func(w *TermWindow) { w.Tenant = 0 }},
		{"企业为负", func(w *TermWindow) { w.Tenant = -1 }},
		{"雇佣为零", func(w *TermWindow) { w.Employment = 0 }},
		{"雇佣为负", func(w *TermWindow) { w.Employment = -1 }},
		{"轴为空", func(w *TermWindow) { w.Axis = "" }},
		{"轴小写", func(w *TermWindow) { w.Axis = "status" }},
		{"未知轴", func(w *TermWindow) { w.Axis = "PAY" }},
		// 日期必须按业务日字面值精确匹配。
		{"日期为空", func(w *TermWindow) { w.Day = "" }},
		{"非真实公历日", func(w *TermWindow) { w.Day = "2026-02-29" }},
		{"日期带时刻", func(w *TermWindow) { w.Day = "2026-12-21T00:00:00Z" }},
		{"日期未补零", func(w *TermWindow) { w.Day = "2026-2-01" }},
		{"日期零年", func(w *TermWindow) { w.Day = "0000-01-01" }},
	}
}

// TestPERTermsPreviousInvalidInput 验证非法请求统一返回参数错误且不返回原行。
func TestPERTermsPreviousInvalidInput(t *testing.T) {
	for _, tc := range perTermsInvalidRequests() {
		w := TermWindow{Tenant: 1, Employment: 2, Axis: "STATUS", Value: "REGULAR", Day: "2026-12-21"}
		tc.change(&w)
		t.Run(tc.name, func(t *testing.T) {
			got, err := w.Previous([]*ent.HcmPerTerm{perTermsCurrent()})
			if got != nil || !errors.Is(err, roles.ErrInvalid) {
				t.Fatalf("Previous 得 (%v, %v)，望 (nil, %v)", got, err, roles.ErrInvalid)
			}
		})
	}
}

// TestPERTermsChains 未授权轴、跨企业与已替代行不能影响目标。
func TestPERTermsChains(t *testing.T) {
	w := TermWindow{1, 2, "STATUS", "REGULAR", "2026-12-21"}
	other, known, replaced := perTermsCurrent(), perTermsCurrent(), perTermsCurrent()
	other.EmploymentID = 3
	replaced.ReplacedBy = &other.EmploymentID
	got, err := w.Previous([]*ent.HcmPerTerm{other, known, replaced})
	if err != nil || got != known {
		t.Fatal("未隔离其他雇佣或误读已替代版本")
	}
	// 没有状态不能默认正式，职级、正式待遇可以首次设立。
	for _, axis := range []string{"GRADE", "PAY_BASIS"} {
		w.Axis, w.Value = axis, "v1"
		got, err = w.Previous([]*ent.HcmPerTerm{known})
		if err != nil || got != nil {
			t.Fatal("首次新增非状态应成功")
		}
	}
}

// TestPERTermsConflicts 缺少状态、同日、预约、断档、重叠和正式重复转正均不得覆盖。
func TestPERTermsConflicts(t *testing.T) {
	w := TermWindow{1, 2, "STATUS", "REGULAR", "2026-12-21"}
	base, same, later, closed, formal := perTermsCurrent(), perTermsCurrent(), perTermsCurrent(), perTermsCurrent(), perTermsCurrent()
	same.ValidFrom = base.ValidFrom.AddDate(0, 0, 20)
	later.ValidFrom = same.ValidFrom.AddDate(0, 0, 1)
	closed.ValidUntil = &later.ValidFrom
	formal.ValueKey = "REGULAR"
	for _, rows := range [][]*ent.HcmPerTerm{nil, {same}, {base, later}, {closed}, {base, base}, {formal}} {
		if got, err := w.Previous(rows); got != nil || !errors.Is(err, roles.ErrConflict) {
			t.Fatal("接受了不合法历史")
		}
	}
}

// TestPERTermsValues 禁止倒转试用、未知等级和占位引用。
func TestPERTermsValues(t *testing.T) {
	for _, w := range []TermWindow{{1, 2, "STATUS", "PROBATION", "2026-12-21"}, {1, 2, "GRADE", "***", "2026-12-21"}, {1, 2, "PAY_BASIS", " ", "2026-12-21"}} {
		if _, err := w.Previous([]*ent.HcmPerTerm{perTermsCurrent()}); !errors.Is(err, roles.ErrInvalid) {
			t.Fatal("采用非法新值")
		}
	}
}
