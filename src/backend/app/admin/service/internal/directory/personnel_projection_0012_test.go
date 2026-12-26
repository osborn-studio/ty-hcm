// 名册按同一行展示的权限，不得转成跨动作、跨期间或跨工资组授权。
package directory

import (
	"slices"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// projection0012 两份可独立查看基础资料的授权，旧名册见人员号，经办可读姓名。
func projection0012() rosterProjection {
	row := scopeproof.Row{Key: "store-a", Group: "X"}
	base := rosterPermit{Action: "roster", Row: row, Period: orgfacts.Period{From: "2026-12-01", Until: "2026-12-05"},
		Fields: map[string][]string{"staffNo": {"read"}, "name": {"masked"}, "personNo": {"read"}, "fte": {"read"}}}
	other := rosterPermit{Action: "handle", Row: row, Period: orgfacts.Period{From: "2026-12-02", Until: "2026-12-04"},
		Fields: map[string][]string{"staffNo": {"read"}, "name": {"read"}, "period": {"read"}}}
	return rosterProjection{base, other}
}

// TestPER0012CombinedExport 旧名册和新职责同时显示，导出不得借经办的原文替代原掩码。
func TestPER0012CombinedExport(t *testing.T) {
	v := projection0012()
	r := &api.PersonnelRosterItem{Name: "合成姓名", PersonNo: "P7"}
	line := &rosterLine{output: r, permit: v.single(&api.PersonnelRosterQuery{}), view: v}
	v.mask(r)
	values, err := rosterExportValues(line, []string{"name", "personNo"})
	if err != nil || r.Name != "合成姓名" || values["name"].mode != "masked" || values["name"].value != "合***" {
		t.Fatal("原掩码列泄露了其他职责的姓名原文")
	}
	// 选择一组只有合并后才可见的原文查询列时，整行没有额外动作资格。
	q := &api.PersonnelRosterQuery{Name: "合成姓名", PersonNo: "P7"}
	line.permit = v.single(q)
	if !v.canQuery(q) || line.permit.Action != "" {
		t.Fatal("跨职责查阅结果被当成一份完整授权")
	}
	if _, err = rosterExportValues(line, []string{"name"}); err != roles.ErrForbidden {
		t.Fatal("跨职责取得的查询结果不应直接导出")
	}
}

// TestPER0012CombinedIntervals 同一期间取授权并集，未重叠部分只能在各自有效期内展示。
func TestPER0012CombinedIntervals(t *testing.T) {
	v := projection0012()
	for _, reverse := range []bool{false, true} {
		if reverse {
			slices.Reverse(v)
		}
		for day, want := range map[string]string{"01": "masked", "02": "read", "03": "read", "04": "masked", "05": ""} {
			// 观察日按名册实际使用的半开区间计算。
			span, err := per.BusinessPeriod("2026-12-"+day, "2026-12-"+day)
			if err != nil {
				t.Fatal(err)
			}
			readers := v.covering(span)
			if readers.mode("name") != want || readers.canQuery(&api.PersonnelRosterQuery{OrderBy: "name"}) != (want == "read") {
				t.Fatalf("第 %s 日的查询资格错误", day)
			}
		}
	}
}

// protectedFact0012 合成真实人员、雇佣、门店及两份授权，特意缺少该段的生效凭据。
func protectedFact0012() (*rosterFacts, *ent.HcmPerSegment) {
	r, v := entryFixture(), projection0012()
	start := time.Date(2028, 3, 12, 0, 0, 0, 0, time.UTC)
	span := orgfacts.Period{From: r.q.Date, Until: "2028-03-13"}
	for i := range v {
		v[i].Row, v[i].Period = r.proof.Rows[0], span
		v[i].Row.Key = "1"
		v[i].Company, v[i].matrix = "co1", per.InitialFieldMatrix()
	}
	// 工资组 X 的主职有姓名原文，名册掩码不够参与排序。
	v[1].State = "ACTIVE"
	delete(v[1].Fields, "period")
	q := &api.PersonnelRosterQuery{Day: r.q.Date, OrderBy: "name"}
	x := &rosterSession{access: r, permits: v, query: q, span: span}
	f := &rosterFacts{rosterSession: x, jobs: map[int64]*ent.HcmPerEmployment{7: {PersonID: 8, EmployerKey: "co1", ValidFrom: start}},
		people: map[int64]*ent.HcmPerPerson{8: {State: "ACTIVE", PersonKey: "other"}}}
	return f, &ent.HcmPerSegment{EmploymentID: 7, OrgID: 1, Kind: "PRIMARY", PayGroup: "X", ValidFrom: start}
}

// TestPER0012InvisibleFault 不可按原文排序的段不能因缺少生效凭据暴露存在性。
func TestPER0012InvisibleFault(t *testing.T) {
	f, s := protectedFact0012()
	if err := f.emit(s); err != roles.ErrConflict {
		t.Fatal("可见主职缺少生效凭据必须拒绝")
	}
	for name, hide := range map[string]func(*rosterFacts, *ent.HcmPerSegment){
		"其他工资组": func(f *rosterFacts, _ *ent.HcmPerSegment) { f.permits[1].Row.Group = "Y" },
		"其他门店":  func(f *rosterFacts, _ *ent.HcmPerSegment) { f.permits[1].Row.Key = "2" },
		"其他期间":  func(f *rosterFacts, _ *ent.HcmPerSegment) { f.permits[1].Period.Until = f.span.From },
		"员工本人":  func(f *rosterFacts, _ *ent.HcmPerSegment) { f.access.q.Actor = "other" },
		"支援段":   func(_ *rosterFacts, s *ent.HcmPerSegment) { s.Kind = "SECONDMENT" },
	} {
		// 与不存在相同，排除在排序、计数、来源摘要和错误之外。
		f, s := protectedFact0012()
		hide(f, s)
		if err := f.emit(s); err != nil || len(f.sources)+len(f.rows)+len(f.shares) != 0 {
			t.Errorf("%s 无权行仍影响结果 %v", name, err)
		}
	}
}

// TestPER0012CombinedShare 只有两份职责合用才能查姓名及人员号时，汇总不得拼接期间和核准量。
func TestPER0012CombinedShare(t *testing.T) {
	v := projection0012()
	q := &api.PersonnelRosterQuery{Name: "合成姓名", PersonNo: "P7"}
	span := v[1].Period
	f := rosterFact{person: &ent.HcmPerPerson{ID: 7}, assignment: orgfacts.Assignment{Kind: "PRIMARY", FTE: "1"}}
	for _, reverse := range []bool{false, true} {
		if reverse {
			slices.Reverse(v)
		}
		// 先证明确有展示权限，再核对计量和汇总。
		if !v.canQuery(q) || v.mode("fte") != "read" || v.mode("period") != "read" {
			t.Fatal("同一日期的可见字段不足以验证跨职责计量")
		}
		x := &rosterSession{query: q}
		x.addVisibleShare(f, v.single(q), span)
		if len(x.shares) != 0 || !x.withholdFTE {
			t.Fatal("跨职责查询被计入汇总份额")
		}
	}
}
