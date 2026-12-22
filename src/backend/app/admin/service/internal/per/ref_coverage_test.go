// 任职依据按完整时间线逐段复核：三类引用各自独立核准，开放末段只认无截止依据。样本为合成组织。
package per_test

import (
	"errors"
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// refCoverageAssignment 合成一段跨月的完整任职：2028-01-15 起至 2028-04-01 之前。
func refCoverageAssignment() orgfacts.Assignment {
	return orgfacts.Assignment{TenantID: 1, OrgID: 11, BookID: 9, Person: "person", Employment: "contract", Segment: "segment",
		Kind: "PRIMARY", Share: "base", FTE: "1", Employer: "company", Worksite: "site", Position: "position", Quota: "quota",
		Occupancy: "occupancy", PayGroup: "group", Payor: "issuer", Currency: "CNY",
		Period: orgfacts.Period{From: "2028-01-15", Until: "2028-04-01"}, Revision: 1, Evidence: "approved"}
}

// refCoverageRefs 为任职整段分别提供岗位、名额占用和工资组三条已核依据。
func refCoverageRefs(a orgfacts.Assignment) []orgfacts.Reference {
	base := orgfacts.Reference{TenantID: a.TenantID, OrgID: a.OrgID, Segment: a.Segment, Period: a.Period, Revision: 1, Evidence: "review"}
	pos, quota, group := base, base, base
	pos.Kind, pos.ID = "POSITION", a.Position
	quota.Kind, quota.ID, quota.Position, quota.Occupancy = "QUOTA", a.Quota, a.Position, a.Occupancy
	group.Kind, group.ID, group.Payor, group.Currency = "PAY_GROUP", a.PayGroup, a.Payor, a.Currency
	return []orgfacts.Reference{pos, quota, group}
}

// TestPERCoverageReferenceContiguous 相接且唯一的依据覆盖完整任职期即通过，调用不改写输入。
func TestPERCoverageReferenceContiguous(t *testing.T) {
	a := refCoverageAssignment()
	rows := refCoverageRefs(a)
	if err := per.CheckReferenceCoverage(a, rows); err != nil {
		t.Fatalf("整段覆盖应通过，实际 %v", err)
	}
	// 岗位在任职期内换版：前段止于 2 月 10 日，新版自 2 月 10 日起相接。
	next := rows[0]
	rows[0].Period.Until, next.Period.From, next.Revision = "2028-02-10", "2028-02-10", 2
	split := append(rows, next)
	before := append([]orgfacts.Reference(nil), split...)
	if err := per.CheckReferenceCoverage(a, split); err != nil {
		t.Fatalf("相接覆盖应通过，实际 %v", err)
	}
	// 校验是只读计算，不得改写依据切片。
	if !reflect.DeepEqual(split, before) {
		t.Fatal("校验改写了传入的依据")
	}
}

// TestPERCoverageReferenceOpenTail 开放末段只能由无截止依据真实覆盖，不能按月末或虚构终点采用。
func TestPERCoverageReferenceOpenTail(t *testing.T) {
	a := refCoverageAssignment()
	a.Period.Until = ""
	// 三类依据都无截止，覆盖开放的任职末段。
	rows := refCoverageRefs(a)
	if err := per.CheckReferenceCoverage(a, rows); err != nil {
		t.Fatalf("无截止依据应覆盖开放末段，实际 %v", err)
	}
	// 任职期内岗位换版：前段有截止，新版自 2 月 10 日起无截止。
	next := rows[0]
	rows[0].Period.Until, next.Period.From, next.Revision = "2028-02-10", "2028-02-10", 2
	if err := per.CheckReferenceCoverage(a, append(rows, next)); err != nil {
		t.Fatalf("相接的无截止岗位依据应通过，实际 %v", err)
	}
}

// TestPERCoverageReferenceOpenTailUncovered 三类依据分别只到某个截止日时盖不住开放末段，伪造长期截止日同样不算无截止。
func TestPERCoverageReferenceOpenTailUncovered(t *testing.T) {
	a := refCoverageAssignment()
	a.Period.Until = ""
	// 依次让岗位、名额占用、工资组各一条依据带有截止日。
	for index, kind := range []string{"岗位", "名额占用", "工资组"} {
		for _, until := range []string{"2028-02-15", "2028-03-01", "9999-12-31"} {
			// 每个场景独立构造依据。
			t.Run(kind+"止于"+until, func(t *testing.T) {
				rows := refCoverageRefs(a)
				rows[index].Period.Until = until
				if err := per.CheckReferenceCoverage(a, rows); !errors.Is(err, orgfacts.ErrMissing) {
					t.Fatalf("开放末段缺依据应报 %v，实际 %v", orgfacts.ErrMissing, err)
				}
			})
		}
	}
}

// refCoverageChange 对任职和依据做一处改动，返回最终的依据切片。
type refCoverageChange func(a *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference

// refCoverageCase 描述一个任职依据场景及其期望的错误分类。
type refCoverageCase struct {
	name   string            // 场景名称
	change refCoverageChange // 对任职和依据的改动
	want   error             // 期望的错误分类，nil 表示应当通过
}

// runRefCoverage 逐个场景构造任职和依据，核对完整时间线校验的错误分类。
func runRefCoverage(t *testing.T, cases []refCoverageCase) {
	t.Helper()
	for _, tc := range cases {
		// 每个场景独立构造样本。
		t.Run(tc.name, func(t *testing.T) {
			a := refCoverageAssignment()
			checkRefCoverage(t, a, tc.change(&a, refCoverageRefs(a)), tc.want)
		})
	}
}

// checkRefCoverage 核对校验结果与期望的错误分类一致。
func checkRefCoverage(t *testing.T, a orgfacts.Assignment, rows []orgfacts.Reference, want error) {
	t.Helper()
	err := per.CheckReferenceCoverage(a, rows)
	// 期望通过时不得有任何错误，期望拒绝时错误分类必须一致。
	if (err == nil) != (want == nil) || !errors.Is(err, want) {
		t.Fatalf("期望 %v，实际 %v", want, err)
	}
}

// refCoverageKeep 不做任何改动。
func refCoverageKeep(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	return rows
}

// refCoverageSplit 返回把第 index 条依据切成两段的改动：前段止于 first，后段自 next 起。
func refCoverageSplit(index int, first, next string) refCoverageChange {
	return func(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
		later := rows[index]
		rows[index].Period.Until, later.Period.From, later.Revision = first, next, 2
		return append(rows, later)
	}
}

// refCoverageEdit 返回只改第 index 条依据的改动。
func refCoverageEdit(edit func(*orgfacts.Reference), index int) refCoverageChange {
	return func(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
		edit(&rows[index])
		return rows
	}
}

// refCoverageAssignmentEdit 返回只改任职的改动。
func refCoverageAssignmentEdit(edit func(*orgfacts.Assignment)) refCoverageChange {
	return func(a *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
		edit(a)
		return rows
	}
}

// refCoverageDuplicate 返回再追加一条相同依据的改动。
func refCoverageDuplicate(index int) refCoverageChange {
	return func(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
		return append(rows, rows[index])
	}
}

// TestPERCoverageReferenceGapPerKind 三类引用分别缺一天都不可生效。
func TestPERCoverageReferenceGapPerKind(t *testing.T) {
	cases := []refCoverageCase{{name: "相接全覆盖", change: refCoverageKeep, want: nil}}
	for index, kind := range []string{"岗位", "名额占用", "工资组"} {
		// 前段止于 2 月 10 日，后段自 2 月 11 日起，中间缺 2 月 10 日。
		cases = append(cases, refCoverageCase{name: kind + "缺一天", change: refCoverageSplit(index, "2028-02-10", "2028-02-11"), want: orgfacts.ErrMissing})
	}
	runRefCoverage(t, cases)
}

// TestPERCoverageReferenceOverlapPerKind 三类引用分别重叠一天都不可生效。
func TestPERCoverageReferenceOverlapPerKind(t *testing.T) {
	// 前段止于 2 月 11 日，后段自 2 月 10 日起，重叠 2 月 10 日。
	cases := []refCoverageCase{
		{name: "岗位重叠一天", change: refCoverageSplit(0, "2028-02-11", "2028-02-10"), want: orgfacts.ErrConflict},
		{name: "名额占用重叠一天", change: refCoverageSplit(1, "2028-02-11", "2028-02-10"), want: orgfacts.ErrConflict},
		{name: "工资组重叠一天", change: refCoverageSplit(2, "2028-02-11", "2028-02-10"), want: orgfacts.ErrConflict},
	}
	runRefCoverage(t, cases)
}

// refCoverageCrossMonth 三类依据分别在 1 月 20 日、2 月 10 日、3 月 15 日换版，前后相接。
func refCoverageCrossMonth(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	for index, day := range []string{"2028-01-20", "2028-02-10", "2028-03-15"} {
		rows = refCoverageSplit(index, day, day)(nil, rows)
	}
	return rows
}

// refCoverageOnlyMonth 三类依据都只覆盖二月。
func refCoverageOnlyMonth(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	for index := range rows {
		rows[index].Period = orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}
	}
	return rows
}

// refCoverageJanuaryMismatch 岗位在 2 月 1 日换版，一月旧版的编号与任职不符。
func refCoverageJanuaryMismatch(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	rows = refCoverageSplit(0, "2028-02-01", "2028-02-01")(nil, rows)
	rows[0].ID = "wrong"
	return rows
}

// refCoverageMarchMissing 工资组依据止于 3 月 1 日，三月整月缺失。
func refCoverageMarchMissing(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	rows[2].Period.Until = "2028-03-01"
	return rows
}

// refCoverageWider 三类依据都从任职生效前开始，到任职截止后一个月才结束。
func refCoverageWider(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	for index := range rows {
		rows[index].Period = orgfacts.Period{From: "2028-01-01", Until: "2028-05-01"}
	}
	return rows
}

// refCoverageSameDay 三类依据都在 2 月 10 日换版，同一天出现多个相同的变化日。
func refCoverageSameDay(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	for index := range rows {
		rows = refCoverageSplit(index, "2028-02-10", "2028-02-10")(nil, rows)
	}
	return rows
}

// refCoverageShuffled 三类依据的换版日与依据顺序相反，变化日要先排序才能切片。
func refCoverageShuffled(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
	for index, day := range []string{"2028-03-15", "2028-01-20", "2028-02-10"} {
		rows = refCoverageSplit(index, day, day)(nil, rows)
	}
	return rows
}

// TestPERCoverageReferenceWholeTimeline 按完整任职期核验而不是只看某一个月：月内齐全但月外缺失或错配都阻断。
func TestPERCoverageReferenceWholeTimeline(t *testing.T) {
	cases := []refCoverageCase{
		{name: "跨月相接全覆盖", change: refCoverageCrossMonth, want: nil},
		{name: "依据只有二月", change: refCoverageOnlyMonth, want: orgfacts.ErrMissing},
		{name: "一月的岗位编号不符", change: refCoverageJanuaryMismatch, want: orgfacts.ErrConflict},
		{name: "三月缺工资组依据", change: refCoverageMarchMissing, want: orgfacts.ErrMissing},
		{name: "依据长于任职期", change: refCoverageWider, want: nil},
		{name: "同一日三类换版", change: refCoverageSameDay, want: nil},
		{name: "变化日乱序", change: refCoverageShuffled, want: nil},
	}
	runRefCoverage(t, cases)
}

// TestPERCoverageReferenceMismatch 岗位、占用、币种、发薪方等条件与任职不符时阻断采用。
func TestPERCoverageReferenceMismatch(t *testing.T) {
	cases := []refCoverageCase{
		{name: "岗位编号不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.ID = "wrong" }, 0), want: orgfacts.ErrConflict},
		{name: "名额编号不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.ID = "wrong" }, 1), want: orgfacts.ErrConflict},
		{name: "名额对应岗位不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Position = "wrong" }, 1), want: orgfacts.ErrConflict},
		{name: "占用依据不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Occupancy = "wrong" }, 1), want: orgfacts.ErrConflict},
		{name: "工资组编号不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.ID = "wrong" }, 2), want: orgfacts.ErrConflict},
		{name: "币种不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Currency = "USD" }, 2), want: orgfacts.ErrConflict},
		{name: "发薪方不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Payor = "wrong" }, 2), want: orgfacts.ErrConflict},
	}
	runRefCoverage(t, cases)
}

// TestPERCoverageReferenceOwnership 依据归属其他企业、组织或任职段，以及凭证或版本缺失，都不得采用。
func TestPERCoverageReferenceOwnership(t *testing.T) {
	cases := []refCoverageCase{
		{name: "归属其他企业", change: refCoverageEdit(func(r *orgfacts.Reference) { r.TenantID++ }, 2), want: orgfacts.ErrMissing},
		{name: "归属其他组织", change: refCoverageEdit(func(r *orgfacts.Reference) { r.OrgID++ }, 0), want: orgfacts.ErrMissing},
		{name: "归属其他任职段", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Segment = "other" }, 1), want: orgfacts.ErrMissing},
		{name: "凭证缺失", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Evidence = "" }, 0), want: orgfacts.ErrMissing},
		{name: "版本缺失", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Revision = 0 }, 1), want: orgfacts.ErrMissing},
		{name: "任职自身凭证缺失", change: refCoverageAssignmentEdit(func(a *orgfacts.Assignment) { a.Evidence = "" }), want: orgfacts.ErrMissing},
	}
	runRefCoverage(t, cases)
}

// refCoverageForeign 追加三条与任职无关的记录：条件错配、带月内边界且期间无效，用来证明无关记录被整体忽略。
func refCoverageForeign(edit func(*orgfacts.Reference)) refCoverageChange {
	return func(_ *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
		for _, r := range rows {
			r.Period, r.ID, r.Evidence = orgfacts.Period{From: "2028-02-20", Until: "2028-13-01"}, "wrong", ""
			edit(&r)
			rows = append(rows, r)
		}
		return rows
	}
}

// TestPERCoverageReferenceIrrelevant 其他企业、组织或任职段的记录按既有口径忽略，不产生边界也不报错。
func TestPERCoverageReferenceIrrelevant(t *testing.T) {
	cases := []refCoverageCase{
		{name: "其他企业", change: refCoverageForeign(func(r *orgfacts.Reference) { r.TenantID++ }), want: nil},
		{name: "其他组织", change: refCoverageForeign(func(r *orgfacts.Reference) { r.OrgID++ }), want: nil},
		{name: "其他任职段", change: refCoverageForeign(func(r *orgfacts.Reference) { r.Segment = "other" }), want: nil},
	}
	runRefCoverage(t, cases)
}

// TestPERCoverageReferenceInvalid 任职期间或适用依据的期间无效、缺少核准账套时整段无效。
func TestPERCoverageReferenceInvalid(t *testing.T) {
	cases := []refCoverageCase{
		{name: "生效日不是公历日", change: refCoverageAssignmentEdit(func(a *orgfacts.Assignment) { a.Period.From = "2028-02-30" }), want: orgfacts.ErrInvalid},
		{name: "截止不晚于生效", change: refCoverageAssignmentEdit(func(a *orgfacts.Assignment) { a.Period.Until = "2028-01-15" }), want: orgfacts.ErrInvalid},
		{name: "缺少核准账套", change: refCoverageAssignmentEdit(func(a *orgfacts.Assignment) { a.BookID = 0 }), want: orgfacts.ErrInvalid},
		{name: "适用依据期间无效", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Period.Until = "2028-13-01" }, 1), want: orgfacts.ErrInvalid},
		{name: "适用依据生效日不是公历日", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Period.From = "2028-02-30" }, 0), want: orgfacts.ErrInvalid},
	}
	runRefCoverage(t, cases)
}

// refCoverageOpen 让任职和三类依据都无截止，再套用各场景原有的改动。
func refCoverageOpen(cases []refCoverageCase) []refCoverageCase {
	opened := make([]refCoverageCase, 0, len(cases))
	for _, tc := range cases {
		// 保留原改动，只是在它之前把任职和依据改成开放末段。
		inner := tc.change
		tc.change = func(a *orgfacts.Assignment, rows []orgfacts.Reference) []orgfacts.Reference {
			a.Period.Until = ""
			for index := range rows {
				rows[index].Period.Until = ""
			}
			return inner(a, rows)
		}
		opened = append(opened, tc)
	}
	return opened
}

// TestPERCoverageReferenceOpenTailMismatch 无截止依据的条件同样要核对，发薪方、币种、凭证不符或依据不唯一都阻断。
func TestPERCoverageReferenceOpenTailMismatch(t *testing.T) {
	cases := []refCoverageCase{
		{name: "无截止依据全覆盖", change: refCoverageKeep, want: nil},
		{name: "发薪方不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Payor = "wrong" }, 2), want: orgfacts.ErrConflict},
		{name: "币种不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Currency = "USD" }, 2), want: orgfacts.ErrConflict},
		{name: "占用依据不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Occupancy = "wrong" }, 1), want: orgfacts.ErrConflict},
		{name: "岗位编号不符", change: refCoverageEdit(func(r *orgfacts.Reference) { r.ID = "wrong" }, 0), want: orgfacts.ErrConflict},
		{name: "凭证缺失", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Evidence = "" }, 2), want: orgfacts.ErrMissing},
		{name: "两条无截止岗位依据", change: refCoverageDuplicate(0), want: orgfacts.ErrConflict},
		{name: "岗位依据迟至 2 月才开始", change: refCoverageEdit(func(r *orgfacts.Reference) { r.Period.From = "2028-02-01" }, 0), want: orgfacts.ErrMissing},
	}
	runRefCoverage(t, refCoverageOpen(cases))
}
