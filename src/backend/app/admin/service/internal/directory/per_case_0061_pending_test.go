// 复核待入职与无权缺列的区别，结构上不适用的值永远不参与筛选。
package directory

import (
	"errors"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// mixedTabBasis 0012 获权键可以无值，也故意放入待入职不应展示的历史值。
func mixedTabBasis() RosterBasis {
	a, b := rosterSample(8, 1, "甲", "0010"), rosterSample(9, 2, "乙", "0020")
	a.Fields["department"], a.Fields["payGroup"] = "一部", "A"
	b.Fields["department"], b.Fields["payGroup"], b.Root = "二部", "B", "人员乙"
	c, d := pendingSample(), pendingSample()
	c.ID, c.Root, c.Fields["store"] = 1, "人员丙", "丙"
	d.ID, d.Root, d.Fields["store"] = 2, "人员丁", "丁"
	// 缺值与无权不同，缺值仍须由授权投影提供键。
	c.Fields["department"], c.Fields["payGroup"] = "", ""
	d.Fields["staffNo"], d.Fields["department"], d.Fields["payGroup"] = "0010", "一部", "A"
	d.History = []string{"9999"}
	return rosterBasis(d, b, c, a)
}

// TestPER0061PendingSort 正反排序时，待入职的三个不适用列始终排后，按稳定号分页。
func TestPER0061PendingSort(t *testing.T) {
	for _, tab := range []string{"ALL", "PENDING"} {
		for _, k := range []string{"department", "staffNo", "payGroup"} {
			for _, desc := range []bool{false, true} {
				q := per.DailyQuery{Tab: tab, OrderBy: k, Descending: desc, Size: 1}
				// 即使待入职的稳定号更小，也应排在在职有值人员之后。
				want := []string{"丙", "丁"}
				if tab == "ALL" {
					first := []string{"甲", "乙"}
					if desc {
						slices.Reverse(first)
					}
					want = append(first, want...)
				}
				checkPendingPages(t, q, want)
			}
		}
	}
}

// checkPendingPages 更换来源顺序不改变快照中的同值次序，页上不提供待入职隐藏列。
func checkPendingPages(t *testing.T, q per.DailyQuery, want []string) {
	t.Helper()
	b := mixedTabBasis()
	for i, name := range want {
		q.Page = i + 1
		got, err := b.Page(q)
		if err != nil || got.Reset || got.Total != len(want) || len(got.Items) != 1 || got.Items[0].Fields["store"] != name {
			t.Errorf("%s/%s 降序=%v 第 %d 页异常 %v", q.Tab, q.OrderBy, q.Descending, q.Page, err)
			return
		}
		// 即使后台出于核权提供过原键，页面不应带出。
		if _, ok := got.Items[0].Fields[q.OrderBy]; ok && (name == "丙" || name == "丁") {
			t.Fatal("借待入职显示隐藏列")
		}
		q.Snapshot = got.Snapshot
		slices.Reverse(b.Works)
	}
}

// TestPER0061PendingFilter 部门支持筛选，工号在共用框完整搜索，不扩充工资组等查询条件。
func TestPER0061PendingFilter(t *testing.T) {
	for _, tab := range []string{"ALL", "PENDING"} {
		b := mixedTabBasis()
		want := 0
		if tab == "ALL" {
			want = 1
		}
		// 两种合法查询都只能命中有权的正式工作。
		for _, q := range []per.DailyQuery{{Tab: tab, Filters: map[string]string{"department": "一部"}}, {Tab: tab, Search: "0010"}} {
			p, e := b.Page(q)
			if e != nil || p.Total != want || p.Total == 1 && p.Items[0].Fields["store"] != "甲" {
				t.Errorf("待入职命中受限条件 %s %v", tab, e)
			}
		}
	}
}

// TestPER0061FilterKeys PRD 6.3 不允许额外按工资组或单独工号键筛选。
func TestPER0061FilterKeys(t *testing.T) {
	b := mixedTabBasis()
	for _, tab := range []string{"ALL", "PENDING"} {
		for _, key := range []string{"payGroup", "staffNo"} {
			_, err := b.Page(per.DailyQuery{Tab: tab, Filters: map[string]string{key: "A"}})
			if !errors.Is(err, roles.ErrInvalid) {
				t.Fatal("扩大筛选键", key)
			}
		}
	}
}

// TestPER0061PendingDenied 混入确实不获权的行，不能用空值掩盖权限缺口。
func TestPER0061PendingDenied(t *testing.T) {
	for _, tab := range []string{"ALL", "PENDING"} {
		row := 0
		if tab == "ALL" {
			row = 1
		}
		for _, key := range []string{"staffNo", "department", "payGroup", "store"} {
			b := mixedTabBasis()
			// 全部页删除在职行授权，待入职页删除待入职行授权。
			delete(b.Works[row].Fields, key)
			q := per.DailyQuery{Tab: tab, OrderBy: key}
			if got, e := b.Page(q); !errors.Is(e, roles.ErrForbidden) || got.Total != 0 {
				t.Errorf("无权排序 %s/%s", tab, key)
			}
			checkDeniedFilter(t, b, tab, key)
		}
	}
}

// checkDeniedFilter 仅对允许的条件验证无权限拒绝。
func checkDeniedFilter(t *testing.T, b RosterBasis, tab, key string) {
	t.Helper()
	if key == "department" || key == "store" {
		q := per.DailyQuery{Tab: tab, Filters: map[string]string{key: "经理部"}}
		if _, e := b.Page(q); !errors.Is(e, roles.ErrForbidden) {
			t.Errorf("无权筛选 %s/%s", tab, key)
		}
	}
}

// TestPER0064PendingExport 同一排序导出所有人，仅获权且结构不适用的单元格可以留空。
func TestPER0064PendingExport(t *testing.T) {
	for _, tab := range []string{"ALL", "PENDING"} {
		for _, key := range []string{"staffNo", "department", "payGroup"} {
			x := trialExport(t)
			x.grant.Basis = mixedTabBasis()
			q := per.DailyQuery{Tab: tab, OrderBy: key, Size: 1}
			page, e := x.grant.Basis.Page(q)
			if e != nil {
				t.Errorf("%s/%s 首页 %v", tab, key, e)
				continue
			}
			// 以第一页同一快照导出全部人。
			q.Snapshot = page.Snapshot
			x.request = DailyExport{Query: q, Fields: []string{"staffNo", "department", "payGroup", "store"}}
			checkPendingFile(t, x, page.Total)
			checkPendingDenied(t, x)
		}
	}
}

// checkPendingDenied 去掉真实权限后，待入职不能再以不适用为由留空通过。
func checkPendingDenied(t *testing.T, x *exportTrial) {
	t.Helper()
	delete(x.grant.Basis.Works[0].Fields, "payGroup")
	if _, err := x.request.Freeze(x.now, x.check); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("无权空单元格")
	}
}

// checkPendingFile 下载实际工作簿核对隐藏列和全量顺序。
func checkPendingFile(t *testing.T, x *exportTrial, total int) {
	t.Helper()
	f, e := x.request.Freeze(x.now, x.check)
	if e != nil {
		t.Fatal("发起", e)
	}
	file, e := f.Generate(x.now, x.check)
	if e != nil {
		t.Fatal("生成", e)
	}
	// 从实际下载字节反查工作簿。
	raw, e := file.Download(x.now, x.check)
	if e != nil {
		t.Fatal("下载", e)
	}
	checkPendingCells(t, raw, total)
}

// checkPendingCells 末两人是待入职，应只剩门店，不能露出工号、名称占位或旧值。
func checkPendingCells(t *testing.T, raw []byte, total int) {
	t.Helper()
	books, e := perfile.ReadWorkbook(raw)
	if e != nil || len(books) != 1 || len(books[0].Rows) != total+1 {
		t.Fatal("筛选全量", e)
	}
	for i, store := range []string{"丙", "丁"} {
		if !slices.Equal(books[0].Rows[total-1+i], []string{"", "", "", store}) {
			t.Fatal("待入职导出含隐藏列")
		}
	}
}
