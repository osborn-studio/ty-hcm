// 供 AI 工具只读的本人待办。授权、回避和代理判断全部沿用两个工作台，这里只留下不涉及人员的几项。
package directory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/snapshotread"
	"google.golang.org/protobuf/proto"
)

// PendingOrg 组织申请的来源标记，人事事项沿用网页的类型编码。
const PendingOrg = "ORG"

// pendingTab 两个工作台里「等本人处理」的页签。
const pendingTab = "pending"

// PendingWork 等本人处理的全部事项，从新到旧。
type PendingWork struct {
	Zone  string        // 账套所在地的时区
	Items []PendingItem // 事项
}

// PendingItem 一件待办，不含姓名、工号、单据内容、意见和提交人。
type PendingItem struct {
	CaseID      int64  // 单据编号，没有单据时为零
	Kind        string // 来源或类型编码
	Title       string // 网页标题，原工号核实的标题带姓名，对外只能用固定说法
	Action      string // 要本人做什么
	Store       string // 门店名称，没有时为空
	SubmittedAt string // 提交时间，世界时间
	Waiting     string // 正在等哪种角色
}

// PendingWork 在调用方的只读快照里取本人待办。不另开事务，被拒绝时也不留审计记录。
func (w Workflow) PendingWork(ctx context.Context, db *ent.Client) (PendingWork, error) {
	if !w.ready(false) {
		return PendingWork{}, ErrForbidden
	}
	// 现有读取都用事务对象，这里取回快照所在的同一个事务。
	tx, err := db.HcmCase.Create().Mutation().Tx()
	if err != nil {
		return PendingWork{}, err
	}
	// 只读摘要，不取人员资料和加密内容。
	w.brief = true
	var out PendingWork
	err = roles.ReadWork(snapshotread.With(ctx), tx, w.Editor.Actor, w.operation(false, func(x *workSession) error {
		var err error
		out, err = x.pendingWork(w)
		return err
	}))
	if err != nil {
		return PendingWork{}, workError(err)
	}
	return out, nil
}

// pendingWork 合并人事和组织两个工作台的待办，按提交时间从新到旧。
func (x *workSession) pendingWork(w Workflow) (PendingWork, error) {
	out, desk := PendingWork{Zone: x.team.Book.TimeZone}, &api.WorkDesk{}
	// 没有核实身份的管理员不是任何单据的办理人。
	if x.me == nil {
		return out, nil
	}
	if err := x.deskPages(w, &api.DeskQuery{Tab: pendingTab}, desk); err != nil {
		return out, err
	}
	// 网页没有给出的时间和组织申请在这里补上。
	if err := x.nameReviewTimes(desk.Items); err != nil {
		return out, err
	}
	if err := x.pendingOrgs(desk); err != nil {
		return out, err
	}
	sortDesk(desk, pendingTab)
	for _, item := range desk.Items {
		out.Items = append(out.Items, pendingItem(item))
	}
	return out, nil
}

// pendingOrgs 加入等本人审批的组织申请。网页没有显示提交时间和要做什么，这里补上。
func (x *workSession) pendingOrgs(desk *api.WorkDesk) error {
	rows, err := x.visibleTickets()
	if err != nil {
		return err
	}
	for _, t := range rows {
		item := t.item()
		if !item.Pending {
			continue
		}
		// 没有名称的申请不显示编号。
		item.Kind, item.Title = PendingOrg, cmp.Or(t.Form.Organization.Name, "组织申请")
		item.RequiredAction = proto.String("审批")
		if at := t.row.SubmittedAt; at != nil {
			item.SubmittedAt = proto.String(at.UTC().Format(time.RFC3339))
		}
		desk.Items = append(desk.Items, item)
	}
	return nil
}

// nameReviews 找出同名核对，按核对编号存放。
func nameReviews(items []*api.WorkItem) map[int64]*api.WorkItem {
	reviews := map[int64]*api.WorkItem{}
	for _, item := range items {
		if id, err := strconv.ParseInt(item.ResultRef, 10, 64); err == nil && item.Kind == "NAME" {
			reviews[id] = item
		}
	}
	return reviews
}

// nameReviewTimes 同名核对在网页上没有提交时间，一次批量取核对发起的时刻。
func (x *workSession) nameReviewTimes(items []*api.WorkItem) error {
	reviews := nameReviews(items)
	if len(reviews) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(reviews))
	rows, err := x.Tx.HcmPerReview.Query().Where(hcmperreview.TenantID(int64(x.Actor.TenantID)), hcmperreview.BookID(x.Actor.BookID), hcmperreview.IDIn(ids...)).
		Select(hcmperreview.FieldID, hcmperreview.FieldCreatedAt).All(x.ctx)
	if err != nil {
		return err
	}
	// 补进原来的事项，不新增也不丢弃。
	for _, row := range rows {
		reviews[row.ID].SubmittedAt = proto.String(row.CreatedAt.UTC().Format(time.RFC3339))
	}
	return nil
}

// pendingItem 只挑出列明的几项，其余内容到此为止。
func pendingItem(item *api.WorkItem) PendingItem {
	return PendingItem{CaseID: item.CaseId, Kind: item.Kind, Title: item.Title, Action: item.GetRequiredAction(),
		Store: item.GetStoreName(), SubmittedAt: item.GetSubmittedAt(), Waiting: pendingWaiting(item)}
}

// pendingWaiting 网页给出的是角色。核对和组织申请网页没有写，用固定说法补上，绝不写姓名。
func pendingWaiting(item *api.WorkItem) string {
	if slices.Contains([]string{"CARD", "NAME", "OLD_STAFF"}, item.Kind) {
		return "核对人"
	}
	if item.GetRequiredAction() == "审批" {
		return cmp.Or(item.GetWaiting(), "审批人")
	}
	return item.GetWaiting()
}
