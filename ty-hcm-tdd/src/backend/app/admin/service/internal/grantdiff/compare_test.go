// 权限差额测试仅使用合成标识，失败信息不展示权限明细。
package grantdiff

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// TestCompareAddedAndRemoved 验证同一批次中的增权和删项。
func TestCompareAddedAndRemoved(t *testing.T) {
	base := directEntry()
	added := base
	added.Row.ItemID = "item-added"
	removed := base
	removed.Row.ItemID = "item-removed"
	report, err := Compare([]Entry{base, removed}, []Entry{added, base})
	assertReport(t, report, err, []Entry{added}, []Entry{removed})
}

// TestCompareRevocation 验证切换后消失的权限全部列入撤销明细。
func TestCompareRevocation(t *testing.T) {
	entry := directEntry()
	report, err := Compare([]Entry{entry}, nil)
	assertReport(t, report, err, nil, []Entry{entry})
}

// TestCompareReorderAndRename 验证调序及三个显示名称变化不构成差额。
func TestCompareReorderAndRename(t *testing.T) {
	first := directEntry()
	second := directEntry()
	second.Row.DirectID++
	second.Row.ItemID = "item-second"
	before := []Entry{first, second}
	after := []Entry{renamed(second), renamed(first)}
	assertNoDifference(t, before, after)
}

// TestComparePrimaryAndBindingKeys 验证租户、成员、绑定及账套均参与语义键。
func TestComparePrimaryAndBindingKeys(t *testing.T) {
	base := directEntry()
	assertSemanticDifference(t, "租户", base, func(e *Entry) { e.TenantID++ })
	assertSemanticDifference(t, "成员", base, func(e *Entry) { e.MemberID++ })
	assertSemanticDifference(t, "绑定", base, func(e *Entry) { e.BindingID++ })
	assertSemanticDifference(t, "账套", base, func(e *Entry) { e.Row.BookID++ })
}

// TestCompareScopeSemantics 验证日期、事项、组织、工资组和直授来源均参与语义键。
func TestCompareScopeSemantics(t *testing.T) {
	base := directEntry()
	assertSemanticDifference(t, "首日", base, func(e *Entry) { e.Row.First = "2027-01-01" })
	assertSemanticDifference(t, "末日", base, func(e *Entry) { e.Row.Last = "2027-12-31" })
	assertSemanticDifference(t, "截止", base, func(e *Entry) { e.Row.Until = e.Row.Until.Add(time.Hour) })
	assertSemanticDifference(t, "事项", base, func(e *Entry) { e.Row.ItemID = "item-other" })
	assertSemanticDifference(t, "组织", base, func(e *Entry) { e.Row.ObjectID = "object-other" })
	assertSemanticDifference(t, "类型", base, func(e *Entry) { e.Row.Kind = "kind-other" })
	assertSemanticDifference(t, "对象键", base, func(e *Entry) { e.Row.Key = "key-other" })
	assertSemanticDifference(t, "工资组", base, func(e *Entry) { e.Row.Group = "group-other" })
	assertSemanticDifference(t, "直授来源", base, func(e *Entry) { e.Row.DirectID++ })
}

// TestCompareRoleSourceSemantics 验证角色及角色授权修订均参与语义键。
func TestCompareRoleSourceSemantics(t *testing.T) {
	base := roleEntry()
	assertSemanticDifference(t, "角色", base, func(e *Entry) { e.Row.RoleID++ })
	assertSemanticDifference(t, "角色授权", base, func(e *Entry) { e.Row.GrantID++ })
}

// TestCompareUntilUsesInstant 验证同一瞬时的不同时区表示不产生差额。
func TestCompareUntilUsesInstant(t *testing.T) {
	before := directEntry()
	after := before
	after.Row.Until = before.Row.Until.In(time.FixedZone("offset", 8*60*60))
	assertNoDifference(t, []Entry{before}, []Entry{after})
}

// TestCompareStableSorting 验证增删明细均按语义键确定性排序。
func TestCompareStableSorting(t *testing.T) {
	first, second := tenantEntry(1), tenantEntry(2)
	third, fourth := tenantEntry(3), tenantEntry(4)
	report, err := Compare([]Entry{third, first}, []Entry{fourth, second})
	assertReport(t, report, err, []Entry{second, fourth}, []Entry{first, third})
}

// TestCompareDoesNotModifyInputs 验证比较及排序不会改写输入切片。
func TestCompareDoesNotModifyInputs(t *testing.T) {
	before := []Entry{tenantEntry(2), tenantEntry(1)}
	after := []Entry{tenantEntry(4), tenantEntry(3)}
	beforeCopy, afterCopy := slices.Clone(before), slices.Clone(after)
	_, err := Compare(before, after)
	// 调用成功后，原始顺序及全部字段必须保持一致。
	if err != nil || !reflect.DeepEqual(before, beforeCopy) || !reflect.DeepEqual(after, afterCopy) {
		t.Fatal("比较函数修改了输入或返回了错误")
	}
}

// TestCompareRejectsDuplicateSemanticKeys 验证任一侧出现重复语义键都会报错。
func TestCompareRejectsDuplicateSemanticKeys(t *testing.T) {
	entry := directEntry()
	assertDuplicate(t, "切换前", []Entry{entry, renamed(entry)}, nil)
	assertDuplicate(t, "切换后", nil, []Entry{entry, renamed(entry)})
}

// TestCompareRejectsInvalidEntries 验证主键和两种互斥授权来源的输入约束。
func TestCompareRejectsInvalidEntries(t *testing.T) {
	assertInvalidMutation(t, "租户主键", func(e *Entry) { e.TenantID = 0 })
	assertInvalidMutation(t, "成员主键", func(e *Entry) { e.MemberID = 0 })
	assertInvalidMutation(t, "绑定主键", func(e *Entry) { e.BindingID = 0 })
	assertInvalidMutation(t, "账套主键", func(e *Entry) { e.Row.BookID = 0 })
	assertInvalidMutation(t, "来源缺失", func(e *Entry) { e.Row.DirectID = 0 })
	assertInvalidMutation(t, "直授非正数", func(e *Entry) { e.Row.DirectID = -1 })
	assertInvalidMutation(t, "直授携带角色", func(e *Entry) { e.Row.RoleID = 1 })
	assertInvalidMutation(t, "直授携带授权", func(e *Entry) { e.Row.GrantID = 1 })
	assertInvalidMutation(t, "角色来源缺角色", func(e *Entry) { *e = roleEntry(); e.Row.RoleID = 0 })
	assertInvalidMutation(t, "角色来源缺授权", func(e *Entry) { *e = roleEntry(); e.Row.GrantID = 0 })
	assertInvalidMutation(t, "角色来源携带直授", func(e *Entry) { *e = roleEntry(); e.Row.DirectID = 1 })
}

// directEntry 返回一条完整且合法的直授合成权限。
func directEntry() Entry {
	return Entry{TenantID: 1, MemberID: 2, BindingID: 3, Row: scopeproof.Row{
		DirectID: 10, First: "2026-01-01", Last: "2026-12-31", BookID: 4,
		ItemID: "item", ItemName: "事项显示名", ObjectID: "object", ObjectName: "组织显示名",
		Kind: "org", Key: "org-key", Group: "payroll-group",
		Until: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}}
}

// roleEntry 返回一条完整且合法的角色授权合成权限。
func roleEntry() Entry {
	entry := directEntry()
	entry.Row.DirectID = 0
	entry.Row.RoleID = 20
	entry.Row.GrantID = 30
	entry.Row.RoleName = "角色显示名"
	return entry
}

// tenantEntry 生成仅租户主键不同的合法合成权限。
func tenantEntry(tenantID uint32) Entry {
	entry := directEntry()
	entry.TenantID = tenantID
	return entry
}

// renamed 仅替换不参与权限语义的三个显示名称。
func renamed(entry Entry) Entry {
	entry.Row.ItemName = "事项新名称"
	entry.Row.RoleName = "角色新名称"
	entry.Row.ObjectName = "组织新名称"
	return entry
}

// assertSemanticDifference 验证指定字段变化会同时产生一条撤销和一条新增。
func assertSemanticDifference(t *testing.T, name string, base Entry, mutate func(*Entry)) {
	t.Run(name, func(t *testing.T) {
		changed := base
		mutate(&changed)
		report, err := Compare([]Entry{base}, []Entry{changed})
		assertReport(t, report, err, []Entry{changed}, []Entry{base})
	})
}

// assertReport 校验错误状态及增删明细，不在失败信息中输出权限字段。
func assertReport(t *testing.T, report Report, err error, added, removed []Entry) {
	t.Helper()
	// 合法输入必须成功，增删内容及顺序必须完全符合预期。
	if err != nil {
		t.Fatal("合法权限比较返回错误")
	}
	if !slices.EqualFunc(report.Added, added, equalEntry) || !slices.EqualFunc(report.Removed, removed, equalEntry) {
		t.Fatalf("增删明细不符：新增 %d 条，撤销 %d 条", len(report.Added), len(report.Removed))
	}
}

// assertNoDifference 验证两组权限在语义上完全一致。
func assertNoDifference(t *testing.T, before, after []Entry) {
	report, err := Compare(before, after)
	assertReport(t, report, err, nil, nil)
}

// equalEntry 比较测试期望中的完整值，包括保留在输出中的显示名称。
func equalEntry(left, right Entry) bool {
	return left == right
}

// assertDuplicate 验证指定输入侧的重复语义键会被拒绝。
func assertDuplicate(t *testing.T, name string, before, after []Entry) {
	t.Run(name, func(t *testing.T) {
		// 重复键属于数据异常，不能静默合并或覆盖。
		if _, err := Compare(before, after); err == nil {
			t.Fatal("重复语义键未报错")
		}
	})
}

// assertInvalidMutation 验证同一个非法值在切换前后两侧都会被拒绝。
func assertInvalidMutation(t *testing.T, name string, mutate func(*Entry)) {
	t.Run(name, func(t *testing.T) {
		entry := directEntry()
		mutate(&entry)
		// 两侧采用相同校验，避免无效数据被单向忽略。
		if _, err := Compare([]Entry{entry}, nil); err == nil {
			t.Fatal("切换前非法输入未报错")
		}
		if _, err := Compare(nil, []Entry{entry}); err == nil {
			t.Fatal("切换后非法输入未报错")
		}
	})
}
