// 名册按单份已核准投影、业务日和筛选结果计人，合成例不依赖上游写入。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perroll"
)

// rosterSample 模拟 0012 处理后的整行可见结果，不提供未授权字段。
func rosterSample(id int64, company uint32, store, number string) per.DailyWork {
	return per.DailyWork{ID: id, Root: "人员甲", Job: "工作" + store, Segment: "段" + store, CompanyID: company,
		From: "2026-01-01", Entry: "2026-01-01", Kind: "PRIMARY",
		Fields: map[string]string{"name": "合成姓名", "company": "公司" + store, "staffNo": number, "store": store, "status": "正式", "date": "2026-01-01"}}
}

// rosterBasis 每次查询都要用当前业务日和当前绑定等依据。
func rosterBasis(rows ...per.DailyWork) RosterBasis {
	return RosterBasis{Today: "2026-12-26", Principal: "本人绑定", Scope: "当前范围", Epoch: "授权版", Watermark: "事实版", Works: rows}
}

// TestPER0061Scope 在可见集合中按人聚合，同日按数字公司号决定工号。
func TestPER0061Scope(t *testing.T) {
	a, b := rosterSample(9, 10, "甲", "0007"), rosterSample(10, 2, "乙", "0008")
	x := rosterBasis(a, b)
	page, err := x.Page(per.DailyQuery{})
	if err != nil || page.Total != 1 || page.Jobs != 2 || len(page.Items) != 1 || !page.Items[0].Multiple || page.Items[0].Fields["staffNo"] != "0008" {
		t.Fatal("集团去重或同日选公司错误", err)
	}
	// 原公司最早入职，筛乙后不能看到原公司或标签。
	x.Works[0].Entry = "2025-12-31"
	page, err = x.Page(per.DailyQuery{})
	if err != nil || page.Items[0].Fields["staffNo"] != "0007" {
		t.Fatal("未选最早入职")
	}
	page, err = x.Page(per.DailyQuery{Filters: map[string]string{"store": "乙"}})
	if err != nil || page.Jobs != 1 || page.Total != 1 || page.Items[0].Multiple || page.Items[0].Fields["company"] != "公司乙" {
		t.Fatal("筛选后泄露其他工作", err)
	}
}

// TestPER0061Dates 门店切段只生效一次，启用前不因实际入职日提前入册。
func TestPER0061Dates(t *testing.T) {
	a, b := rosterSample(9, 10, "甲", "0007"), rosterSample(10, 10, "乙", "0007")
	a.Until, b.From, b.Job = "2026-01-16", "2026-01-16", a.Job
	a.Entry, b.Entry = "2025-01-01", "2025-01-01"
	x := rosterBasis(a, b)
	for day, store := range map[string]string{"2026-01-15": "甲", "2026-01-16": "乙"} {
		page, err := x.Page(per.DailyQuery{Day: day})
		if err != nil || page.Total != 1 || page.Items[0].Fields["store"] != store {
			t.Fatal("调店日界", day, err)
		}
	}
	// 启用日前不补历史。
	if page, err := x.Page(per.DailyQuery{Day: "2025-12-31"}); err != nil || page.Total != 0 {
		t.Fatal("早于启用日")
	}
}

// TestPER0061Exit 最后工作日仍在册，截止未确认不算已离职。
func TestPER0061Exit(t *testing.T) {
	w := rosterSample(1, 1, "甲", "0007")
	w.LastDay = "2026-12-25"
	x := rosterBasis(w)
	page, err := x.Page(per.DailyQuery{Day: w.LastDay})
	if err != nil || page.Total != 1 {
		t.Fatal("最后工作日漏人")
	}
	page, err = x.Page(per.DailyQuery{Tab: "ALL"})
	if err != nil || page.Total != 0 {
		t.Fatal("未确认不属名册")
	}
}

// TestPER0061Latest 已确认结束按最后工作日选最近一条。
func TestPER0061Latest(t *testing.T) {
	w := rosterSample(1, 1, "甲", "0007")
	w.LastDay = "2026-12-25"
	w.Confirmed = true
	old := rosterSample(2, 2, "乙", "0008")
	old.LastDay, old.Confirmed, old.Until = "2026-11-30", true, "2026-12-01"
	page, err := rosterBasis(old, w).Page(per.DailyQuery{Tab: "EXITED"})
	if err != nil || page.Total != 1 || page.Items[0].Fields["staffNo"] != "0007" {
		t.Fatal("未按最近结束日")
	}
}

// pendingSample 预计入职日晚于查询日，提交后已处于办理期间。
func pendingSample() per.DailyWork {
	w := rosterSample(3, 3, "丙", "")
	w.Job, w.Segment, w.Entry, w.Kind = "", "", "2027-01-03", "ENTRY"
	w.Progress, w.Submitted, w.Valid, w.Reentry = "BLOCKED", true, true, true
	return w
}

// TestPER0061Pending 只收有效已送审的单，受阻与结果未明分开。
func TestPER0061Pending(t *testing.T) {
	q := per.DailyQuery{Tab: "PENDING"}
	w := pendingSample()
	page, err := rosterBasis(w).Page(q)
	if err != nil || page.Total != 1 || page.Jobs != 0 || page.Items[0].Progress != "BLOCKED" {
		t.Fatal("受阻漏标", err)
	}
	w.Progress = "RESULT_UNKNOWN"
	page, err = rosterBasis(w).Page(q)
	if err != nil || page.Items[0].Progress != w.Progress {
		t.Fatal("结果未明")
	}
	// 已送但无效、未提交、退回及终止均不可入册。
	for _, state := range []string{"DRAFT", "RETURNED", "REJECTED", "CANCELLED", "TERMINATED", "FILL", "SUPPLEMENT", "VERIFY", "APPLIED", "未定义"} {
		w.Progress = state
		if p, e := rosterBasis(w).Page(q); e != nil || p.Total != 0 {
			t.Fatal("错误进入待入职", state)
		}
	}
}

// TestPER0061Priority 全部页优先在职，已离职重入只显示一行。
func TestPER0061Priority(t *testing.T) {
	q := per.DailyQuery{Tab: "ALL"}
	w := pendingSample()
	left := rosterSample(1, 2, "甲", "0007")
	left.LastDay, left.Confirmed = "2026-12-01", true
	page, err := rosterBasis(left, w).Page(q)
	if err != nil || page.Total != 1 || !page.Items[0].Reentering || page.Items[0].Fields["staffNo"] != "0007" {
		t.Fatal("重入丢失")
	}
	// 在职优先且不计已离职的公司。
	active := rosterSample(2, 1, "乙", "0008")
	page, err = rosterBasis(w, active, left).Page(q)
	if err != nil || page.Total != 1 || page.Items[0].Reentering || page.Items[0].Multiple || page.Items[0].Fields["staffNo"] != "0008" {
		t.Fatal("在职未优先")
	}
}

// TestPER0061InvalidEntry 无效与未提交分别排除。
func TestPER0061InvalidEntry(t *testing.T) {
	q := per.DailyQuery{Tab: "ALL"}
	w := pendingSample()
	w.Valid = false
	if p, e := rosterBasis(w).Page(q); e != nil || p.Total != 0 {
		t.Fatal("失效")
	}
	w.Valid, w.Submitted = true, false
	if p, e := rosterBasis(w).Page(q); e != nil || p.Total != 0 {
		t.Fatal("未提交")
	}
}

// TestPER0061Search 共用输入框只做全匹配，获权历史号命中多人均保留。
func TestPER0061Search(t *testing.T) {
	a, b := rosterSample(10, 10, "甲", "0007"), rosterSample(2, 2, "乙", "0008")
	b.Root = "人员乙"
	a.History, b.History = []string{"0000"}, []string{"0000"}
	x := rosterBasis(a, b)
	for key, count := range map[string]int{"合成姓名": 2, "合成": 0, "0000": 2, "000": 0, "0008": 1} {
		p, err := x.Page(per.DailyQuery{Search: key})
		if err != nil || p.Total != count {
			t.Fatal("全匹配错误", key, err)
		}
	}
	// 历史号不得脱离其工作和范围。
	p, err := x.Page(per.DailyQuery{Search: "0007", Filters: map[string]string{"store": "乙"}})
	if err != nil || p.Total != 0 {
		t.Fatal("跨范围命中")
	}
}

// TestPER0061Reject 禁用列即使为空集也不得排序、过滤，无授权依据不返回空成功。
func TestPER0061Reject(t *testing.T) {
	x := rosterBasis()
	for _, field := range []string{"identity.number", "bank.number", "salary", "phone", "note", "未知"} {
		if _, err := x.Page(per.DailyQuery{OrderBy: field}); err == nil {
			t.Fatal("禁列排序", field)
		}
		if _, err := x.Page(per.DailyQuery{Filters: map[string]string{field: "值"}}); err == nil {
			t.Fatal("禁列筛选", field)
		}
	}
}

// TestPER0061InvalidQuery 即使查询空名单也必须验证输入。
func TestPER0061InvalidQuery(t *testing.T) {
	x := rosterBasis()
	for _, q := range []per.DailyQuery{{Day: "2026-02-29"}, {Tab: "HISTORY"}, {Size: 101}, {Page: -1}} {
		if _, err := x.Page(q); err == nil {
			t.Fatal("日期、页签或分页越界")
		}
	}
	x.Scope = ""
	if _, err := x.Page(per.DailyQuery{}); err == nil {
		t.Fatal("缺权限依据")
	}
}

// TestPER0061Snapshot 同值按数字键稳定排序，授权变化时旧页回到新首页。
func TestPER0061Snapshot(t *testing.T) {
	a, b := rosterSample(10, 10, "甲", "0007"), rosterSample(2, 2, "乙", "0008")
	b.Root = "人员乙"
	q := per.DailyQuery{Size: 1, OrderBy: "name", Descending: true}
	x := rosterBasis(a, b)
	first, err := x.Page(q)
	if err != nil || len(first.Items) != 1 || first.Total != 2 || first.Items[0].Fields["staffNo"] != "0008" || first.Snapshot == "" {
		t.Fatal("第一页")
	}
	// 同一排序下继续翻页。
	q.Page, q.Snapshot = 2, first.Snapshot
	second, err := x.Page(q)
	if err != nil || second.Reset || second.Items[0].Fields["staffNo"] != "0007" {
		t.Fatal("同值次序")
	}
	checkRosterReset(t, x, q)
}

// checkRosterReset 限权代次变动即废旧页。
func checkRosterReset(t *testing.T, x RosterBasis, q per.DailyQuery) {
	t.Helper()
	x.Epoch = "权限更新"
	fresh, err := x.Page(q)
	if err != nil || !fresh.Reset || fresh.Page != 1 || fresh.Snapshot == q.Snapshot || fresh.Items[0].Fields["staffNo"] != "0008" {
		t.Fatal("失效未回首")
	}
}

// TestPER0061Projection 只回传允许的显示列，缺名不显示内部编号。
func TestPER0061Projection(t *testing.T) {
	a := rosterSample(10, 10, "甲", "0007")
	a.Fields["company"], a.Fields["salary"], a.Fields["phone"] = "", "1", "000001"
	p, err := rosterBasis(a).Page(per.DailyQuery{})
	if err != nil || p.Items[0].Fields["company"] != "名称未设置" || p.Items[0].Fields["salary"] != "" || p.Items[0].Fields["phone"] != "" {
		t.Fatal("投影漏限")
	}
	// 当前号不可见时也不允许用历史号试探。
	delete(a.Fields, "staffNo")
	a.History = []string{"0099"}
	if _, err = rosterBasis(a).Page(per.DailyQuery{OrderBy: "staffNo"}); err == nil {
		t.Fatal("无权仍可排序")
	}
	if p, err = rosterBasis(a).Page(per.DailyQuery{Search: "0099"}); err == nil && p.Total != 0 {
		t.Fatal("无权命中历史号")
	}
}

// shareSample 为主岗、支援各提供已获权的同一份额。
func shareSample() RosterBasis {
	a, b := rosterSample(1, 1, "甲", "0007"), rosterSample(2, 1, "乙", "0007")
	b.Job, b.Kind = a.Job, "SECONDMENT"
	x := rosterBasis(a, b)
	x.Shares = &perroll.DailyShares{Scope: orgfacts.Scope{TenantID: 1, BookID: 2, OrgIDs: []uint32{3}}, Segments: map[string]orgfacts.Assignment{}}
	// 核准量必须能与雇佣、段、期间和人员绑定。
	for _, w := range x.Works {
		x.Shares.Segments[w.Segment] = orgfacts.Assignment{TenantID: 1, BookID: 2, OrgID: 3, Person: w.Root, Employment: w.Job, Segment: w.Segment, Kind: w.Kind, Share: "份额", FTE: "1.0", Employer: "公司", PayGroup: "月薪", Revision: 1, Evidence: "已批", Period: orgfacts.Period{From: w.From}}
	}
	return x
}

// TestPER0061Shares 主岗、支援按份额去重，不能用已选代表行漏掉矛盾。
func TestPER0061Shares(t *testing.T) {
	x := shareSample()
	p, err := x.Page(per.DailyQuery{})
	if err != nil || p.Total != 1 || p.Jobs != 1 || p.Segments != 2 || p.FTE != "1" || p.Items[0].Fields["store"] != "甲" || len(p.Items[0].Support) != 1 || p.Items[0].Support[0] != "乙" {
		t.Fatal("支援重复或未标", err)
	}
	x.Shares.Segments["段乙"] = orgfacts.Assignment{}
	// 先筛甲，只计甲。
	p, err = x.Page(per.DailyQuery{Filters: map[string]string{"store": "甲"}})
	if err != nil || p.FTE != "1" || len(p.Items[0].Support) != 0 {
		t.Fatal("未命中行参与汇总")
	}
	if _, err = x.Page(per.DailyQuery{}); err == nil {
		t.Fatal("缺份额依据")
	}
}

// TestPER0061ShareConflicts 零、缺失、异值和工资组不一致分别处理。
func TestPER0061ShareConflicts(t *testing.T) {
	x := shareSample()
	for key, a := range x.Shares.Segments {
		a.FTE = "0"
		x.Shares.Segments[key] = a
	}
	if p, e := x.Page(per.DailyQuery{}); e != nil || p.FTE != "0" || p.Total != 1 {
		t.Fatal("零被当作缺值", e)
	}
	// 同一支援份额必须与父段一致。
	for _, v := range [][2]string{{"", "月薪"}, {"1", "月薪"}, {"0", "日薪"}} {
		a := x.Shares.Segments["段乙"]
		a.FTE, a.PayGroup = v[0], v[1]
		x.Shares.Segments["段乙"] = a
		if _, err := x.Page(per.DailyQuery{}); err == nil {
			t.Fatal("份额矛盾")
		}
	}
}

// TestPER0061BadFacts 输入期间或任职种类不明不能视作当前在职。
func TestPER0061BadFacts(t *testing.T) {
	w := rosterSample(1, 1, "甲", "0007")
	for _, field := range []*string{&w.Entry, &w.From, &w.Until, &w.Kind, &w.LastDay} {
		before := *field
		*field = "非法"
		if _, err := rosterBasis(w).Page(per.DailyQuery{}); err == nil {
			t.Fatal("无效依据")
		}
		*field = before
	}
}

// TestPER0061TabProjection 待入职不带正式工号与工资组，已离职不保留在职标签。
func TestPER0061TabProjection(t *testing.T) {
	w := pendingSample()
	w.Fields["staffNo"], w.Fields["payGroup"] = "受限号", "受限组"
	p, err := rosterBasis(w).Page(per.DailyQuery{Tab: "PENDING"})
	if err != nil || p.Total != 1 || p.Items[0].Fields["staffNo"] != "" || p.Items[0].Fields["payGroup"] != "" || p.Items[0].Fields["status"] != "待入职" {
		t.Fatal("待入职带出正式资料")
	}
	// 不能用隐藏的旧工号搜索待入职。
	p, err = rosterBasis(w).Page(per.DailyQuery{Tab: "PENDING", Search: "受限号"})
	if err != nil || p.Total != 0 {
		t.Fatal("隐藏号参与命中")
	}
	w = rosterSample(1, 1, "甲", "0007")
	w.LastDay, w.Confirmed, w.Progress = "2026-01-01", true, "受限"
	p, err = rosterBasis(w).Page(per.DailyQuery{Tab: "EXITED"})
	if err != nil || p.Items[0].Fields["status"] != "已离职" || p.Items[0].Progress != "" {
		t.Fatal("已离职标签或进度错误")
	}
}

// TestPER0061CompanyBeforeKind 跨公司先选最早入职和最小公司号，在同一工作内才优先主岗。
func TestPER0061CompanyBeforeKind(t *testing.T) {
	a, b := rosterSample(7, 2, "甲", "0007"), rosterSample(8, 10, "乙", "0008")
	a.Kind = "PART_TIME"
	for _, entry := range []string{"2025-12-31", "2026-01-01"} {
		a.Entry = entry
		// 后来公司有主岗不能掩盖先入职公司的可见兼岗。
		for _, x := range []RosterBasis{rosterBasis(a, b), rosterBasis(b, a)} {
			p, err := x.Page(per.DailyQuery{})
			if err != nil || p.Total != 1 || p.Jobs != 2 || len(p.Items) != 1 || p.Items[0].Fields["staffNo"] != "0007" {
				t.Fatalf("选公司误受岗位类型影响 %s %v", entry, err)
			}
		}
	}
}
