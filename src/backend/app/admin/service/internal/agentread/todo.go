package agentread

import (
	"context"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// pendingPage 网页「待我处理」的站内路径。
const pendingPage = "/#/app/workbench/pending"

// otherMatter 不认识的事项统一写法，宁可说得少，也不把原标题带出去。
const otherMatter = "其他事项"

// todoRow 一件待办的全部字段。
type todoRow struct {
	Title          string `json:"title"`          // 固定说法，不带姓名和工号
	Kind           string `json:"kind"`           // 事项类型
	RequiredAction string `json:"requiredAction"` // 要本人做什么
	Store          string `json:"store"`          // 门店
	SubmittedAt    string `json:"submittedAt"`    // 提交时间，账套所在地的时间
	Waiting        string `json:"waiting"`        // 正在等哪种角色
	Path           string `json:"path"`           // 网页里的位置，组织申请为空
}

// todoKinds 列明的标题和对应类型。新增事项没有登记以前，一律显示其他事项。
var todoKinds = map[string]string{
	"员工入职": "入职", "入职改期": "入职",
	"员工异动": "调动", "晋升": "调动", "支援提前结束": "调动",
	"员工离职": "离职", "改离职日期": "离职", "取消离职": "离职", "离职日期延后": "离职", "撤销离职": "离职",
	"姓名证件更正": "资料更正", "身份更正": "资料更正", "合并档案": "资料更正", "撤销误合并": "资料更正",
	"银行卡核对": "银行卡核对", "同名核对": "同名核对",
}

// read 取本人待办，时间按账套所在地显示。
func (d Desk) read(ctx context.Context, db *ent.Client, g agentaccess.Grant) (any, *listing, error) {
	work, err := d(ctx, db, g.Actor)
	if err != nil {
		return nil, nil, err
	}
	zone, err := time.LoadLocation(work.Zone)
	if err != nil {
		return nil, nil, err
	}
	return nil, &listing{total: len(work.Items), row: func(i int) any { return todo(work.Items[i], zone) }}, nil
}

// todo 把一件待办换成对外的七项。
func todo(item directory.PendingItem, zone *time.Location) todoRow {
	title, kind := todoName(item)
	return todoRow{Title: title, Kind: kind, RequiredAction: plain(item.Action), Store: plain(item.Store),
		SubmittedAt: localTime(item.SubmittedAt, zone), Waiting: plain(item.Waiting), Path: todoPath(item)}
}

// todoName 原工号核实的网页标题带姓名和工号，按类型改用固定说法；组织申请可以用组织名称。
func todoName(item directory.PendingItem) (title, kind string) {
	switch item.Kind {
	case directory.PendingOrg:
		return plain(item.Title), "组织"
	case "OLD_STAFF":
		return "核实原工号", "原工号核实"
	}
	if kind = todoKinds[item.Title]; kind != "" {
		return item.Title, kind
	}
	return otherMatter, otherMatter
}

// todoPath 有单据编号的带上编号，没有的只到待办页。组织申请在网页上没有办理页，留空。
func todoPath(item directory.PendingItem) string {
	switch {
	case item.Kind == directory.PendingOrg:
		return ""
	case item.CaseID <= 0:
		return pendingPage
	}
	return pendingPage + "?caseId=" + strconv.FormatInt(item.CaseID, 10)
}

// localTime 换成账套所在地的时间并带上时区。没有时间时为空，不用查询时间代替。
func localTime(stamp string, zone *time.Location) string {
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return ""
	}
	return at.In(zone).Format(time.RFC3339)
}
