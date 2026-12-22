// 复核时段与叶级条件在同一行，不能跨事项拼接。
package allocation

import (
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeview"
)

// previous 仅对已选的旧对象展示原分配期限及本事项的业务日期。
func (d *decision) previous(item scopecatalog.Item, v scopeview.Item, limit bool) {
	old, period := v.Selected, ""
	// 角色上限与成员分配分别读取。
	if limit {
		d.item = item
		old, period = v.Limit, limitPeriod(v.Until)
	} else {
		period = memberPeriod(moment(d.view.From), d.view.Until, v.DateFrom, v.DateTo)
	}
	// 使用核准目录顺序，避免预览和确认的摘要发生漂移。
	for _, obj := range item.Objects {
		// 与原选择逐条匹配。
		if slices.Contains(old, obj.ID) {
			d.before = append(d.before, label(item, obj)+period)
			d.previousLine(item, obj, v)
		}
	}
}

// startText 即时生效不将动态取时写进前后两次比较的预览内容。
func (d *decision) startText() string {
	// 只有预约分配具有固定的开始时刻。
	if d.from.Equal(d.now) {
		return "确认时生效"
	}
	return moment(d.from)
}

// memberPeriod 授权时刻按 UTC 表达，业务日保留账套日历值。
func memberPeriod(start string, until time.Time, first, last string) string {
	return " · 分配 " + start + " 至 " + moment(until) + "（不含） · 业务日 " + first + " 至 " + last + "（含）"
}

// limitPeriod 角色配置只记录上限截止时刻，不引用个人分配期限。
func limitPeriod(until time.Time) string {
	return " · 上限截止 " + moment(until) + "（不含）"
}

// nextMember 原文和核对行共用本次落库条件和归属截止。
func (d *decision) nextMember(item scopecatalog.Item, o scopecatalog.Object, scope memberwrite.Scope, end time.Time) {
	d.scopes = append(d.scopes, scope)
	first, last := scope.DateFrom.Format(time.DateOnly), scope.DateTo.Format(time.DateOnly)
	d.after = append(d.after, label(item, o)+memberPeriod(d.startText(), end, first, last))
	// 旧单笔办理只保留原文。
	if d.review == nil {
		return
	}
	line := scopeLine(item, o, first, last)
	line.Until, line.Immediate = moment(end), d.immediate
	// 只有明确预约的起点才能在预览时冻结。
	if !line.Immediate {
		line.From = moment(d.from)
	}
	d.review.AfterRows = append(d.review.AfterRows, line)
}

// scopeLine 仅沿用当前事项中已获权的名称和原有组别限制。
func scopeLine(item scopecatalog.Item, o scopecatalog.Object, first, last string) *api.MemberScopeLine {
	return &api.MemberScopeLine{ItemId: item.ID, ItemName: item.Name, ObjectId: o.ID, ObjectName: o.Name, Group: o.Group, DateFrom: first, DateTo: last}
}

// previousLine 编辑原段沿用已核验的撤销截止和原业务日。
func (d *decision) previousLine(item scopecatalog.Item, obj scopecatalog.Object, v scopeview.Item) {
	if d.review == nil {
		return
	}
	line := scopeLine(item, obj, v.DateFrom, v.DateTo)
	line.From, line.Until = moment(d.view.From), moment(d.view.Until)
	d.review.BeforeRows = append(d.review.BeforeRows, line)
}
