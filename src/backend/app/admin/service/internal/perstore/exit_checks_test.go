// 离职交接与复聘校验仅使用合成实体，不触达数据库或网络服务。
package perstore

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// perExitPaid 返回一笔具有明确回执的已确认单发交接。
func perExitPaid() *ent.HcmPerHandoff {
	receipt := "receipt-1"
	return &ent.HcmPerHandoff{
		ID: 1, Kind: "PAID", SourceItem: "payroll:1", PeriodKey: "2026-12",
		State: "CONFIRMED", ReceiptRef: &receipt,
	}
}

// perExitItems 返回一笔单发及其合法补差。
func perExitItems() []*ent.HcmPerHandoff {
	paid := perExitPaid()
	return []*ent.HcmPerHandoff{
		paid,
		{ID: 2, Kind: "ADJUST", SourceItem: paid.SourceItem, PeriodKey: paid.PeriodKey, PriorID: &paid.ID},
	}
}

// TestPERExitItemsAcceptsConfirmedChain 验证合法补差及外层处理的其他类型可通过。
func TestPERExitItemsAcceptsConfirmedChain(t *testing.T) {
	items := perExitItems()
	items[1].State = "PENDING"
	items = append(items, &ent.HcmPerHandoff{ID: 3, Kind: "DISPUTE", SourceItem: "case:1", PeriodKey: "2026-12"})
	if err := CheckExitItems(items); err != nil {
		t.Fatalf("合法离职清单被拒绝：%v", err)
	}
}

// perExitItemsCase 描述对合法清单的一项冲突改动。
type perExitItemsCase struct {
	name   string                     // 场景名称
	change func([]*ent.HcmPerHandoff) // 单项冲突改动
}

// perExitInvalidItems 提供来源、回执及补差链的反例。
func perExitInvalidItems() []perExitItemsCase {
	return []perExitItemsCase{
		{"来源为空", func(v []*ent.HcmPerHandoff) { v[0].SourceItem = "" }},
		{"期间为空", func(v []*ent.HcmPerHandoff) { v[0].PeriodKey = "" }},
		{"单发未确认", func(v []*ent.HcmPerHandoff) { v[0].State = "PENDING" }},
		{"单发无回执", func(v []*ent.HcmPerHandoff) { v[0].ReceiptRef = nil }},
		{"单发空回执", func(v []*ent.HcmPerHandoff) { v[0].ReceiptRef = new(string) }},
		// 补差必须绑定已确认的同一原项目。
		{"补差无原项", func(v []*ent.HcmPerHandoff) { v[1].PriorID = nil }},
		{"补差原项为零", func(v []*ent.HcmPerHandoff) { v[1].PriorID = new(int64) }},
		{"补差原项为负", func(v []*ent.HcmPerHandoff) { id := int64(-1); v[1].PriorID = &id }},
		{"补差原项不存在", func(v []*ent.HcmPerHandoff) { id := int64(99); v[1].PriorID = &id }},
		{"原项未确认", func(v []*ent.HcmPerHandoff) { v[0].State = "PENDING" }},
		{"原项不是单发", func(v []*ent.HcmPerHandoff) { v[0].Kind = "OTHER" }},
		{"原项来源不同", func(v []*ent.HcmPerHandoff) { v[0].SourceItem = "payroll:2" }},
		{"原项期间不同", func(v []*ent.HcmPerHandoff) { v[0].PeriodKey = "2026-11" }},
	}
}

// TestPERExitItemsRejectsInvalidItems 验证空清单、空行及非法交接均返回冲突。
func TestPERExitItemsRejectsInvalidItems(t *testing.T) {
	for _, items := range [][]*ent.HcmPerHandoff{nil, {nil}} {
		if err := CheckExitItems(items); !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("非法空清单得 %v，望 %v", err, roles.ErrConflict)
		}
	}
	// 每项改动都必须由同一业务冲突表达。
	for _, tc := range perExitInvalidItems() {
		items := perExitItems()
		tc.change(items)
		if err := CheckExitItems(items); !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("%s得 %v，望 %v", tc.name, err, roles.ErrConflict)
		}
	}
}

// TestPERExitItemsRejectsDuplicates 验证业务三元组及单发回执均不可重复。
func TestPERExitItemsRejectsDuplicates(t *testing.T) {
	duplicate := *perExitPaid()
	duplicate.ID, duplicate.ReceiptRef = 3, new(string)
	*duplicate.ReceiptRef = "receipt-2"
	items := append(perExitItems(), &duplicate)
	if err := CheckExitItems(items); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("重复来源项目得 %v，望 %v", err, roles.ErrConflict)
	}
	// 不同来源项目也不能复用同一已确认回执。
	duplicate.SourceItem, duplicate.ReceiptRef = "payroll:2", perExitPaid().ReceiptRef
	if err := CheckExitItems([]*ent.HcmPerHandoff{perExitPaid(), &duplicate}); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("重复回执得 %v，望 %v", err, roles.ErrConflict)
	}
}

// perRehireDay 返回复聘核准的统一业务日。
func perRehireDay() time.Time {
	return time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
}

// perRehireExited 返回在复聘日排他截止且已有离职原单的雇佣。
func perRehireExited() *ent.HcmPerEmployment {
	until, exitRef := perRehireDay(), "exit-1"
	return &ent.HcmPerEmployment{
		ID: 1, PersonID: 7, EmployerKey: "company-a", ValidFrom: until.AddDate(0, 0, -20),
		ValidUntil: &until, ExitRef: &exitRef,
	}
}

// TestPERExitRehireAcceptsExitedCompany 验证截止当日可复聘且其他公司不影响。
func TestPERExitRehireAcceptsExitedCompany(t *testing.T) {
	exited := perRehireExited()
	other := &ent.HcmPerEmployment{ID: 2, PersonID: 7, EmployerKey: "company-b", ValidFrom: perRehireDay().AddDate(0, 0, 1)}
	if err := CheckRehire([]*ent.HcmPerEmployment{exited, other}, "company-a", perRehireDay()); err != nil {
		t.Fatalf("合法复聘被拒绝：%v", err)
	}
}

// perRehireCase 描述对已离职雇佣快照的一项冲突改动。
type perRehireCase struct {
	name   string                      // 场景名称
	change func(*ent.HcmPerEmployment) // 单项冲突改动
}

// perRehireInvalidRows 提供离职事实、在职冲突和无效日期反例。
func perRehireInvalidRows() []perRehireCase {
	return []perRehireCase{
		{"没有离职原单", func(v *ent.HcmPerEmployment) { v.ExitRef = nil }},
		{"离职原单为空", func(v *ent.HcmPerEmployment) { v.ExitRef = new(string) }},
		{"截止日晚于复聘日", func(v *ent.HcmPerEmployment) { *v.ValidUntil = perRehireDay().AddDate(0, 0, 1) }},
		{"雇佣未截止", func(v *ent.HcmPerEmployment) { v.ValidUntil = nil }},
		// 预定的未来工作段也视为冲突。
		{"未来雇佣", func(v *ent.HcmPerEmployment) {
			v.ValidFrom = perRehireDay().AddDate(0, 0, 1)
			*v.ValidUntil = v.ValidFrom.AddDate(0, 0, 1)
		}},
		{"目标公司不存在", func(v *ent.HcmPerEmployment) { v.EmployerKey = "company-b" }},
		{"起点为零", func(v *ent.HcmPerEmployment) { v.ValidFrom = time.Time{} }},
		{"截止为零", func(v *ent.HcmPerEmployment) { *v.ValidUntil = time.Time{} }},
		{"期间零长", func(v *ent.HcmPerEmployment) { *v.ValidUntil = v.ValidFrom }},
		{"期间倒序", func(v *ent.HcmPerEmployment) { *v.ValidUntil = v.ValidFrom.AddDate(0, 0, -1) }},
	}
}

// TestPERExitRehireRejectsInvalidRows 验证离职依据、占用及雇佣日期不合法时冲突。
func TestPERExitRehireRejectsInvalidRows(t *testing.T) {
	for _, tc := range perRehireInvalidRows() {
		row := perRehireExited()
		tc.change(row)
		err := CheckRehire([]*ent.HcmPerEmployment{row}, "company-a", perRehireDay())
		if !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("%s得 %v，望 %v", tc.name, err, roles.ErrConflict)
		}
	}
}

// TestPERExitRehireRejectsInvalidInput 验证空快照、空行、人员混用及无效复聘日。
func TestPERExitRehireRejectsInvalidInput(t *testing.T) {
	day := perRehireDay()
	if err := CheckRehire(nil, "company-a", day); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("空快照得 %v，望 %v", err, roles.ErrConflict)
	}
	if err := CheckRehire([]*ent.HcmPerEmployment{nil}, "company-a", day); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("空行得 %v，望 %v", err, roles.ErrConflict)
	}
	// 不得将其他人员混入同一人的雇佣快照。
	other := perRehireExited()
	other.PersonID++
	if err := CheckRehire([]*ent.HcmPerEmployment{perRehireExited(), other}, "company-a", day); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("人员混用得 %v，望 %v", err, roles.ErrConflict)
	}
	perRehireInvalidRequest(t)
}

// perRehireInvalidRequest 核对空公司及零时刻、非正年份日期。
func perRehireInvalidRequest(t *testing.T) {
	t.Helper()
	for day, company := range map[time.Time]string{perRehireDay(): "", time.Time{}: "company-a", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC): "company-a"} {
		if err := CheckRehire([]*ent.HcmPerEmployment{perRehireExited()}, company, day); !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("非法复聘请求得 %v，望 %v", err, roles.ErrConflict)
		}
	}
}
