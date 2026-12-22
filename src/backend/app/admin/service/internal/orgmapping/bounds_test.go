// 核对生效时间、跨企业隔离、失效映射根和空白经营期间。
package orgmapping

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// expectConflict 旧授权或失效映射被拒绝时不得返回部分账套数量。
func expectConflict(t *testing.T, q Query, links []*ent.HcmBookOrg, books []*ent.HcmBook) {
	t.Helper()
	n, err := Check(q, links, books)
	if n != 0 || !errors.Is(err, ErrConflict) {
		t.Fatalf("未能阻断无效映射 %d %v", n, err)
	}
}

// TestWindowNoHistory 已截止映射不按今日组织树重算，未映射时段及新增节点不凭空补主账套。
func TestWindowNoHistory(t *testing.T) {
	q := timeline()
	a, b := link(7, 98, true), link(8, 8, true)
	a.ValidUntil = &q.At
	b.ValidFrom = instant(2, 7)
	q.Rows = append(q.Rows, orgperiod.Node{ID: 8, ParentID: 1, Name: "直营", Code: "D8", Kind: "STORE", From: "2028-03-02", Status: "ON"})
	// 旧账套的映射已经失效，新增门店只按明确的后续映射核对。
	n, err := Check(q, []*ent.HcmBookOrg{a, b}, ledger())
	if n != 1 || err != nil {
		t.Fatalf("历史或无映射段被误用 %d %v", n, err)
	}
	check(t, nil, 0, nil)
	b.ValidFrom = instant(1, 15)
	expectConflict(t, q, []*ent.HcmBookOrg{a, b}, ledger())
}

// TestEndRoot 映射根停用之后即使仅用于汇总也必须终止对应映射。
func TestEndRoot(t *testing.T) {
	q := timeline()
	q.Rows[5].Until = "2028-03-02"
	off := q.Rows[5]
	off.Status, off.From, off.Until = "OFF", off.Until, ""
	q.Rows = append(q.Rows, off)
	a := link(7, 5, false)
	a.Purpose = "SUMMARY"
	expectConflict(t, q, []*ent.HcmBookOrg{a}, ledger())
	// 映射与停用同一时刻结束时不再有阻断关系。
	end := instant(1, 16)
	a.ValidUntil = &end
	n, err := Check(q, []*ent.HcmBookOrg{a}, ledger())
	if n != 1 || err != nil {
		t.Fatalf("停用时已结束的映射冲突 %d %v", n, err)
	}
}

// TestDistinctLedger 仅计入本次涉及的不同启用账套，且保留来源时刻。
func TestDistinctLedger(t *testing.T) {
	books := ledger()
	books[1].Status = "DISABLED"
	a, b, c := link(7, 2, false), link(7, 3, false), link(8, 3, true)
	from := a.ValidFrom
	n, err := Check(timeline(), []*ent.HcmBookOrg{a, b, c}, books)
	if n != 1 || err != nil || a.ValidFrom != from {
		t.Fatalf("账套数量或原始时刻错误 %d %v", n, err)
	}
}

// TestInvalidInputs 核准时刻及企业和账套时区均不可缺省。
func TestInvalidInputs(t *testing.T) {
	q := timeline()
	items := []*ent.HcmBookOrg{link(7, 2, true)}
	q.Zone = ""
	expectConflict(t, q, items, ledger())
	q.Zone = "bad/calendar"
	expectConflict(t, q, items, ledger())
	q = timeline()
	q.At = time.Time{}
	expectConflict(t, q, items, ledger())
	q = timeline()
	q.TenantID = 0
	expectConflict(t, q, items, ledger())
	// 账套也不能采用本机时区或虚构时区。
	books := ledger()
	books[0].TimeZone = "Local"
	expectConflict(t, timeline(), items, books)
	books[0].TimeZone = "invalid/book"
	expectConflict(t, timeline(), items, books)
}

// TestInvalidMapping 跨企业、未知账套和无效区间不得按现有组织降级解释。
func TestInvalidMapping(t *testing.T) {
	q, books := timeline(), ledger()
	a := link(7, 2, false)
	rows := []*ent.HcmBookOrg{a}
	expectConflict(t, q, rows, books[1:])
	a.TenantID = 2
	expectConflict(t, q, rows, books)
	// 越界编号不能通过取低位匹配合法品牌。
	a.TenantID, a.OrgID = 1, 1<<32+2
	expectConflict(t, q, rows, books)
	// 起点必须存在且早于明确的截止时刻。
	a.OrgID, a.ValidFrom = 2, time.Time{}
	expectConflict(t, q, rows, books)
	a.ValidFrom = instant(2, 8)
	a.ValidUntil = &a.ValidFrom
	expectConflict(t, q, rows, books)
	a.ValidUntil = nil
	books[0].TenantID = 2
	expectConflict(t, q, rows, books)
}

// TestBookEligibility 账套来源有歧义或映射早于企业开通时不允许补用后面的组织。
func TestBookEligibility(t *testing.T) {
	q, books := timeline(), ledger()
	a := link(7, 2, false)
	links := []*ent.HcmBookOrg{a}
	expectConflict(t, q, links, append(books, books[0]))
	// 未识别的账套状态不能作为已停用处理。
	expectConflict(t, q, links, []*ent.HcmBook{{ID: 7, TenantID: 1, Status: "UNKNOWN"}})
	// 有明确映射的早期区间必须能回读对应的有效组织。
	q.At = time.Date(2027, 12, 27, 0, 0, 0, 0, time.UTC)
	a.ValidFrom = q.At
	expectConflict(t, q, links, books)
	// 映射刚好在企业启用时开始时，允许更早存在空白时段。
	a.ValidFrom = time.Date(2027, 12, 31, 16, 0, 0, 0, time.UTC)
	if n, err := Check(q, links, books); n != 1 || err != nil {
		t.Fatalf("核准首日未衔接 %d %v", n, err)
	}
}

// TestDaylightSaving 企业切换夏令时当天只有二十三小时，按固定时长推进会漏判重复主核算。
func TestDaylightSaving(t *testing.T) {
	q := timeline()
	q.Zone, q.At = "America/New_York", instant(12, 5)
	q.Rows[3].Until, q.Rows[4].From = "2028-03-13", "2028-03-13"
	direct, brand := link(7, 5, false), link(8, 3, true)
	end := instant(13, 4)
	direct.ValidUntil = &end
	links := []*ent.HcmBookOrg{direct, brand}
	// 本地零点恰好结束旧映射不产生重叠。
	if n, err := Check(q, links, ledger()); n != 2 || err != nil {
		t.Fatalf("夏令时交界未衔接 %d %v", n, err)
	}
	end = end.Add(time.Nanosecond)
	expectConflict(t, q, links, ledger())
}

// TestMidnightJump 零点被夏令时跳过的营业日，从当日实际首个时刻生效。
func TestMidnightJump(t *testing.T) {
	q := timeline()
	q.At = time.Date(2018, 11, 3, 5, 0, 0, 0, time.UTC)
	q.Zone = "America/Sao_Paulo"
	// 该地 11 月 4 日从凌晨一点开始。
	for i := range q.Rows {
		q.Rows[i].From = "2018-11-01"
	}
	q.Rows[3].Until, q.Rows[4].From = "2018-11-04", "2018-11-04"
	direct, brand := link(7, 5, false), link(8, 3, true)
	end := time.Date(2018, 11, 4, 3, 0, 0, 0, time.UTC)
	direct.ValidFrom, brand.ValidFrom, direct.ValidUntil = q.At, q.At, &end
	links := []*ent.HcmBookOrg{direct, brand}
	if n, err := Check(q, links, ledger()); n != 2 || err != nil {
		t.Fatalf("夏令时首个有效时刻判错 %d %v", n, err)
	}
	end = end.Add(time.Nanosecond)
	expectConflict(t, q, links, ledger())
}
