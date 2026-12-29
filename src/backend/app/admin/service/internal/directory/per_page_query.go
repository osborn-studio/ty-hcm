// 列表的筛选、件数和翻页一律在当前授权投影上执行。
package directory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// ErrPageChanged 名单版本过期，调用人应清空旧快照并回第一页。
var ErrPageChanged = errors.New("名单已更新，请回到第一页")

// pageTabs 各类进度由 DeskCase 归类，空页签仍显示零件。
var pageTabs = map[string][]string{
	"ENTRY": {"全部", "待发起", "等员工", "等 HR 核验", "审批中", "待到岗", "已入职", "已取消"},
	"MOVE":  {"全部", "待提交", "审批中", "审批卡住", "待生效", "没办成", "已生效", "已取消"},
	"EXIT":  {"全部", "待提交", "审批中", "审批卡住", "待离职", "没办成", "已离职", "已取消"},
}

// pageChanges 只按已批准的异动轴命名。
var pageChanges = map[string]string{"STATUS": "转正", "TRANSFER": "调店或调岗", "GRADE": "晋升", "PAY_BASIS": "调薪", "SECONDMENT": "临时支援", "PART_TIME": "增加兼岗", "END_PART": "结束兼岗", "END_SUPPORT": "支援提前结束", "RELATION": "变更用工类型"}

// pageFilter 工作台与三个列表共享的选择条件。
type pageFilter struct {
	keyword string // 完整姓名或工号
	store   string // 当前可见门店编号
	from    string // 起日
	to      string // 止日
}

// valid 日期采用自然日闭区间，编号不接受前导符或浮点文本。
func (f pageFilter) valid() bool {
	if f.store != "" {
		id, err := strconv.ParseUint(f.store, 10, 32)
		if err != nil || id == 0 || fmt.Sprint(id) != f.store {
			return false
		}
	}
	// 非法日期和颠倒区间不能解释成无筛选条件。
	for _, day := range []string{f.from, f.to} {
		if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
			return false
		}
	}
	return (f.to == "" || f.from <= f.to) && len(f.keyword) <= 256 && strings.TrimSpace(f.keyword) == f.keyword
}

// contains 不将缺失日期混入有限的查询区间。
func (f pageFilter) contains(day string) bool {
	return (f.from == "" && f.to == "") || (day != "" && day >= f.from && (f.to == "" || day <= f.to))
}

// validPage 校验分类专有条件和分页边界。
func validPage(kind string, q *api.PersonnelPageQuery) bool {
	if q == nil || pageTabs[kind] == nil || q.Page < 0 || q.PageSize < 0 || q.PageSize > 100 || len(q.Snapshot) > 128 {
		return false
	}
	if q.Tab != "" && !slices.Contains(pageTabs[kind], q.Tab) {
		return false
	}
	return validPageFilters(kind, q)
}

// validPageFilters 限制各单据类型能使用的筛选项。
func validPageFilters(kind string, q *api.PersonnelPageQuery) bool {
	if kind != "ENTRY" && q.Waiting != "" || kind == "MOVE" && q.CompanyKey != "" || len(q.CompanyKey) > 128 || len(q.Waiting) > 120 {
		return false
	}
	// 类型精确匹配目录，不将未知类型解释为全部。
	if q.MoveType != "" && (kind != "MOVE" || !validMoveLabel(q.MoveType)) {
		return false
	}
	return (pageFilter{q.Keyword, q.StoreId, q.From, q.To}).valid()
}

// validMoveLabel 前端按中文类型筛选。
func validMoveLabel(label string) bool {
	for _, v := range pageChanges {
		if label == v {
			return true
		}
	}
	return false
}

// PersonnelPages 在工作流共享锁内完成授权、批量装载和名单比对。
func (w Workflow) PersonnelPages(ctx context.Context, kind string, q *api.PersonnelPageQuery) (*api.PersonnelPageReply, error) {
	if !validPage(kind, q) {
		return nil, ErrInvalid
	}
	out := &api.PersonnelPageReply{Page: max(q.Page, 1), PageSize: q.PageSize, Counts: map[string]string{}}
	if out.PageSize == 0 {
		out.PageSize = 20
	}
	// 空范围也只给空页，不能从件数看出未获权的门店。
	err := w.run(ctx, false, false, func(x *workSession) error {
		rows, err := x.storePages(w, kind, q)
		if err != nil {
			return err
		}
		out.Scopes = exitFilterScopes(rows)
		return x.pageResult(out, q, kind, rows)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// pageResult 只遍历同一批已经完成姓名核对的结果。
func (x *workSession) pageResult(out *api.PersonnelPageReply, q *api.PersonnelPageQuery, kind string, rows []*pageTicket) error {
	counts := map[string]int{}
	for _, p := range rows {
		if !p.matches(q.Keyword, kind != "ENTRY") {
			continue
		}
		counts["全部"]++
		counts[p.row.Tab]++
		if q.Tab == "" || q.Tab == "全部" || q.Tab == p.row.Tab {
			out.Items = append(out.Items, p.row)
		}
	}
	// 排序和快照均不得依赖数据库未指定的顺序。
	for _, tab := range pageTabs[kind] {
		out.Counts[tab] = fmt.Sprint(counts[tab])
	}
	out.Total = fmt.Sprint(len(out.Items))
	return x.pageSlice(out, q, kind)
}

// pageSlice 核实名单未变化后才允许截取分页。
func (x *workSession) pageSlice(out *api.PersonnelPageReply, q *api.PersonnelPageQuery, kind string) error {
	out.Snapshot = orgDigest(x.Actor.UserID, x.Actor.BookID, kind, q.Tab, out.PageSize, q.Keyword, q.CompanyKey, q.StoreId, q.MoveType, q.Waiting, q.From, q.To, out.Counts, out.Items)
	if (q.Page > 1 || q.Snapshot != "") && q.Snapshot != out.Snapshot {
		return ErrPageChanged
	}
	first := min(int64(out.Page-1)*int64(out.PageSize), int64(len(out.Items)))
	out.Items = out.Items[first:min(first+int64(out.PageSize), int64(len(out.Items)))]
	return nil
}
