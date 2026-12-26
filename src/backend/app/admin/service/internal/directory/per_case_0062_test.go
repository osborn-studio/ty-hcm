// 详情只接受当次重核的合成投影。切工作、历史穿透均不可沿用上次内容。
package directory

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// detailFixture 每家公司的工号、字段和备注分别装配。
func detailFixture() (DetailRequest, DetailBasis) {
	scope := DetailScope{Employment: 8, Company: 2}
	q := DetailRequest{Target: DetailTarget{DetailScope: scope, Day: "2026-12-26"}, Principal: "当前绑定"}
	q.Return = per.DailyQuery{Day: q.Target.Day, Tab: "ALL", Page: 3, Size: 20, Snapshot: "原页", Filters: map[string]string{"store": "乙"}}
	b := DetailBasis{Target: q.Target, Principal: q.Principal, Today: q.Target.Day, Current: true, Work: rosterSample(9, 2, "乙", "0008")}
	b.Work.Fields["bank.number"] = "名单夹带"
	b.Copies = []DetailCopy{{DetailScope: scope, Key: "bank.number", Value: "0000000000000001", Current: true, Open: true, Audited: true, From: "2026-10-01"}}
	b.Notes = []perstore.WorkNoteVersion{{Employment: 8, Edition: 2, On: "2026-12-26", Value: "已到店"}}
	b.Events = []DetailEvent{{DetailScope: scope, On: "2026-11-10", Kind: "转岗", Handler: "甲经办", Source: DetailSource{Case: 31, Revision: 2}}}
	return q, b
}

// readDetail 每次模拟装配一份由 0012 逐叶筛选的当前读取结果。
func readDetail(b DetailBasis) DetailRead {
	return func(DetailTarget) (DetailBasis, error) { return b, nil }
}

// TestPER0062Current 有权取完整原值，卡、工资和照片不从名单列透传。
func TestPER0062Current(t *testing.T) {
	q, b := detailFixture()
	pay, photo := b.Copies[0], b.Copies[0]
	pay.Key, pay.Value, pay.Unit, pay.Currency = "salary", "12345.60", "MONTH", "CNY"
	photo.Key, photo.Value = "bank.photo", "当次获权材料引用"
	b.Copies = append(b.Copies, pay, photo)
	got, e := q.Read(readDetail(b))
	if e != nil || got.Fields["staffNo"] != "0008" || got.Fields["bank.number"] != "" || got.Note.Value != "已到店" {
		t.Fatal("工作详情", e)
	}
	// 明文金额不能转浮点，受控照片不退回文件名或卡尾。
	if len(got.Private) != 3 || got.Private[pay.Key].Value != pay.Value || got.Private[pay.Key].Unit != "MONTH" || got.Private[pay.Key].Currency != "CNY" || got.Private["bank.number"].Value != "0000000000000001" || got.Private[photo.Key].Value != photo.Value {
		t.Fatal("完整授权未按原文展示")
	}
}

// TestPER0062Switch 第二公司读取必须重载，拒收旧工作、旧账和失权响应。
func TestPER0062Switch(t *testing.T) {
	q, b := detailFixture()
	got, err := q.Read(readDetail(b))
	if err != nil || len(got.Private) != 1 {
		t.Fatal("初次打开")
	}
	q.Target.DetailScope = DetailScope{Employment: 10, Company: 3}
	for i, load := range []DetailRead{readDetail(b), func(DetailTarget) (DetailBasis, error) { return b, roles.ErrNotFound }} {
		v, e := q.Read(load)
		if !errors.Is(e, roles.ErrNotFound) || v.Fields != nil || v.Private != nil || v.Note.Value != "" {
			t.Errorf("旧公司响应 %d", i)
		}
	}
}

// TestPER0062Rebind 同一人员的另一家有权工作也不得拼接前一家的敏感内容、轨迹及备注。
func TestPER0062Rebind(t *testing.T) {
	q, b := detailFixture()
	q.Target.DetailScope = DetailScope{Employment: 10, Company: 3}
	b.Target, b.Work = q.Target, rosterSample(11, 3, "丙", "0010")
	v, e := q.Read(readDetail(b))
	if e != nil || v.Fields["staffNo"] != "0010" || len(v.Private)+len(v.Events) != 0 || v.Note.Value != "" {
		t.Fatal("切换后串公司", e)
	}
	b.Principal = "其他账套"
	if _, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrNotFound) {
		t.Fatal("未核绑定")
	}
}

// TestPER0062Original 原单和复查限原工作精确修订，撤权时不保留内容。
func TestPER0062Original(t *testing.T) {
	q, b := detailFixture()
	v, e := q.Read(readDetail(b))
	if e != nil || len(v.Events) != 1 {
		t.Fatal("原单链接", e)
	}
	src := v.Events[0].Source
	old := originalCopies(&b, src)
	// 调用方原筛选随后变化，不得污染返回路径。
	q.Return.Filters["store"] = "甲"
	original, e := v.Original(src, readDetail(b))
	if e != nil || len(original.Private) != 1 || original.Private["bank.number"].Value != old.Value || original.Note.Value != "" {
		t.Fatal("原修订", e)
	}
	if original.Return.Filters["store"] != "乙" || original.Return.Tab != "ALL" || original.Return.Page != 3 || original.Return.Snapshot != "原页" || original.Return.Day != "2026-12-26" {
		t.Fatal("丢失返回位置")
	}
	assertRevoked(t, v, src, b)
}

// originalCopies 同时放入当前卡、原版本和另一修订。
func originalCopies(b *DetailBasis, src DetailSource) DetailCopy {
	b.Target.Source = src
	old := b.Copies[0]
	old.Current, old.Source, old.Value = false, src, "0000000000000002"
	stale := old
	stale.Source.Revision++
	b.Copies = append(b.Copies, old, stale)
	return old
}

// assertRevoked 无可点原单和原单被撤权都不能读取。
func assertRevoked(t *testing.T, v DetailView, src DetailSource, b DetailBasis) {
	calls := 0
	revoked := func(target DetailTarget) (DetailBasis, error) {
		calls++
		if target != b.Target {
			t.Fatal("未按原引用重查")
		}
		return b, roles.ErrNotFound
	}
	got, e := v.Original(src, revoked)
	if calls != 1 || !errors.Is(e, roles.ErrNotFound) || got.Private != nil {
		t.Fatal("撤权后仍返回")
	}
	// 未展示过的修订不进入加载器。
	src.Revision++
	if _, e = v.Original(src, revoked); !errors.Is(e, roles.ErrNotFound) || calls != 1 {
		t.Fatal("可猜版本穿透")
	}
}

// TestPER0062Past 本工作早于新卡的副本不可从现值补齐，暂留和无查看回执不交付。
func TestPER0062Past(t *testing.T) {
	q, b := detailFixture()
	q.Target.Day, q.Return.Day, b.Target.Day = "2026-12-24", "2026-12-24", "2026-12-24"
	old := b.Copies[0]
	old.Current, old.Source, old.Value, old.Until = false, b.Events[0].Source, "原卡", "2026-12-25"
	b.Copies = append(b.Copies, old)
	v, e := q.Read(readDetail(b))
	if e != nil || v.Private["bank.number"].Value != "原卡" || v.Note.Value != "" {
		t.Fatal("按查询日取当时版本", e)
	}
	checkMissingCopy(t, q, b, old)
}

// checkMissingCopy 逐项验证处理前提，不混入上一项的失效依据。
func checkMissingCopy(t *testing.T, q DetailRequest, b DetailBasis, old DetailCopy) {
	for i, change := range []func(*DetailCopy){
		func(c *DetailCopy) { c.Open = false }, func(c *DetailCopy) { c.Current = true }, func(c *DetailCopy) { c.Audited = false },
		func(c *DetailCopy) { c.Until = q.Target.Day }, func(c *DetailCopy) { c.From = "2026-12-25" },
		func(c *DetailCopy) { c.Value = "****0001" }, func(c *DetailCopy) { c.Employment++ }, func(c *DetailCopy) { c.Source = DetailSource{} },
	} {
		b.Copies[1] = old
		change(&b.Copies[1])
		if v, e := q.Read(readDetail(b)); e != nil || len(v.Private) != 0 {
			t.Errorf("旧件回填或来源失效 %d", i)
		}
	}
}

// TestPER0062Exit 误带的当前标记也不能让已离职或尚未启用的工作看到新卡。
func TestPER0062Exit(t *testing.T) {
	q, b := detailFixture()
	b.Work.LastDay, b.Work.Confirmed = "2026-12-23", true
	got, e := q.Read(readDetail(b))
	if e != nil || got.Fields["status"] != "已离职" || len(got.Private) > 0 {
		t.Fatal("已离职看到现值", e)
	}
	// 截止未确认或首段尚未启用都不应进入本工作。
	b.Work.Confirmed = false
	if _, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrNotFound) {
		t.Fatal("已过截止未确认")
	}
	b.Work.LastDay, b.Work.From = "", "2026-12-27"
	if _, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrNotFound) {
		t.Fatal("尚未生效")
	}
}

// TestPER0062InvalidLink 变动日期或修订异常不应产生可穿透入口。
func TestPER0062InvalidLink(t *testing.T) {
	q, b := detailFixture()
	b.Events[0].On = "2026-02-30"
	if v, e := q.Read(readDetail(b)); e == nil || v.Events != nil || v.Private != nil {
		t.Fatal("非法日期仍显示")
	}
	q, b = detailFixture()
	b.Events[0].Source.Revision = 0
	if v, e := q.Read(readDetail(b)); e == nil || v.Events != nil {
		t.Fatal("原单缺修订仍显示")
	}
}

// TestPER0062Posts 主岗、兼岗和支援按当日实段列示，历史只保留查询日以前的获权变动。
func TestPER0062Posts(t *testing.T) {
	q, b := detailFixture()
	attachPosts(&b)
	future := b.Events[0]
	future.On = "2026-12-27"
	b.Events = append(b.Events, future)
	got, e := q.Read(readDetail(b))
	if e != nil || len(got.Posts) != 3 || got.Posts[2].Kind != "SECONDMENT" || got.Posts[2].Fields["store"] != "SECONDMENT" {
		t.Fatal("当日岗位", e)
	}
	if len(got.Events) != 1 || got.Events[0].Kind != "转岗" || got.Events[0].Handler != "甲经办" {
		t.Fatal("已获权变动")
	}
}

// attachPosts 追加三个当日段、一个已结束段和一份其他工作。
func attachPosts(b *DetailBasis) {
	for i, kind := range []string{"PRIMARY", "PART_TIME", "SECONDMENT", "SECONDMENT", "PART_TIME"} {
		w := rosterSample(int64(10+i), 2, kind, "0008")
		w.Kind, w.Job, w.Segment = kind, b.Work.Job, string(rune('甲'+i))
		if i == 3 {
			w.Until = b.Target.Day
		}
		if i == 4 {
			w.Job = "另一份工作"
		}
		b.Posts = append(b.Posts, w)
	}
}

// TestPER0062Summary 只返回本工作有权且已接的摘要，故障重试不返回旧金额或链接。
func TestPER0062Summary(t *testing.T) {
	q, b := detailFixture()
	src := DetailSource{Case: 52, Revision: 6}
	row := DetailSummary{Target: b.Target, Kind: "contract", Text: "合同至年底", Source: src}
	b.Summaries = []DetailSummary{row, {Target: b.Target, Kind: "attendance", Text: "过期数量", Failed: true, Source: src}, {Target: b.Target, Kind: "未知", Text: "异常"}}
	v, e := q.Read(readDetail(b))
	if e != nil || len(v.Summaries) != 2 || v.Summaries[0].Text != row.Text || !v.Summaries[1].Failed || v.Summaries[1].Text != "" || v.Summaries[1].Source != (DetailSource{}) {
		t.Fatal("摘要故障泄露", e)
	}
	b.Target.Source = src
	assertRevoked(t, v, src, b)
	// 下次重新读取成功，不使用上一次的数量。
	b.Target.Source = DetailSource{}
	b.Summaries[0].Target.Employment++
	b.Summaries[1].Text, b.Summaries[1].Failed = "已接通", false
	next, e := q.Read(readDetail(b))
	if e != nil || len(next.Summaries) != 1 || next.Summaries[0].Text != "已接通" {
		t.Fatal("摘要重试", e)
	}
}

// TestPER0062SourceSnapshot 只从本修订交付基本信息，不借用详情现值。
func TestPER0062SourceSnapshot(t *testing.T) {
	q, b := detailFixture()
	v, e := q.Read(readDetail(b))
	if e != nil {
		t.Fatal(e)
	}
	src := v.Events[0].Source
	originalCopies(&b, src)
	b.Original = &DetailSnapshot{Target: b.Target, Work: rosterSample(10, 2, "原门店", "0001")}
	original, e := v.Original(src, readDetail(b))
	if e != nil || original.Fields["store"] != "原门店" || original.Fields["staffNo"] != "0001" {
		t.Fatal("原单读取", e)
	}
	// 主动混入另一修订，所有正文一起封闭。
	b.Original.Target.Source.Revision++
	if denied, e := v.Original(src, readDetail(b)); !errors.Is(e, roles.ErrNotFound) || denied.Fields != nil || denied.Private != nil {
		t.Fatal("版本漂移仍返回")
	}
}

// TestPER0062EndedPosts 已离职工作不能仅凭孤立段继续展示当前岗位。
func TestPER0062EndedPosts(t *testing.T) {
	q, b := detailFixture()
	b.Posts = []per.DailyWork{b.Work}
	b.Work.LastDay, b.Work.Confirmed = "2026-12-23", true
	v, e := q.Read(readDetail(b))
	if e != nil || len(v.Posts) != 0 {
		t.Fatal("已离职仍有当前岗位", e)
	}
}

// TestPER0062NoInternalFields 逐叶过滤后禁止借内部字段、歧义旧值或掩码替代原文。
func TestPER0062NoInternalFields(t *testing.T) {
	q, b := detailFixture()
	card := b.Copies[0]
	b.Copies[0].Key = "识别内容"
	v, e := q.Read(readDetail(b))
	if e != nil || len(v.Private) > 0 || v.Fields["bank.number"] != "" {
		t.Fatal("内部资料外泄")
	}
	b.Copies = []DetailCopy{card, card}
	if v, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrConflict) || v.Private != nil {
		t.Fatal("重复项被接受")
	}
}

// TestPER0062ClosedNote 只封闭受限备注，不泄露原文，不退回前版，保留其他详情。
func TestPER0062ClosedNote(t *testing.T) {
	q, b := detailFixture()
	b.Notes = append(b.Notes, perstore.WorkNoteVersion{Employment: 8, Edition: 3, On: q.Target.Day, Value: "联系 138-0000-0000", Legacy: true, Proven: true})
	got, e := q.Read(readDetail(b))
	if e != nil || got.Note.Edition != 3 || !got.Note.Unavailable || got.Note.Value != "" || got.Note.Cleared || got.Fields["staffNo"] != "0008" || len(got.Private) != 1 {
		t.Fatal("备注不应阻断详情", e)
	}
	// 有歧义的版本和错误的生效日仍是结构损坏。
	b.Notes[1].Edition = 2
	if _, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("重复版本", e)
	}
	b.Notes[1].Edition, b.Notes[1].On = 3, "2026-02-30"
	if _, e = q.Read(readDetail(b)); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("非法日期", e)
	}
}
