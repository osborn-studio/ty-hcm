// 名册和详情使用同一个授权快照，原始工作编号不离开服务端。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Daily 详情必须从当前筛选、分页和原快照定位。
func (s SelfAccess) Daily(ctx context.Context, in *api.DailyRosterRequest, vault data.SecretRepo) (*api.DailyRosterReply, error) {
	q := DailyRequest(in)
	return rosterWork(ctx, s, false, func(x *rosterSession) (*api.DailyRosterReply, error) {
		r, err := x.readDay(s, q, vault)
		if err != nil {
			return nil, err
		}
		return r.pageFor(q, in.Key)
	})
}

// pageFor 对代表行生成只在当前登录、快照内有效的标记。
func (r *dailyRead) pageFor(q per.DailyQuery, key string) (*api.DailyRosterReply, error) {
	b := r.basis
	page, err := b.Page(q)
	if err != nil {
		return nil, err
	}
	if key != "" && q.Snapshot != page.Snapshot {
		return nil, roles.ErrConflict
	}
	list, _, err := b.currentList(q)
	if err != nil {
		return nil, err
	}
	return r.pageItems(page, list.Window(page.Page, q.Size), key)
}

// pageItems 不可把另一页的行键拿到当前条件下读详情。
func (r *dailyRead) pageItems(page DailyPage, lines []per.DailyLine, key string) (*api.DailyRosterReply, error) {
	out := &api.DailyRosterReply{Total: int32(page.Total), Jobs: int32(page.Jobs), Segments: int32(page.Segments), Snapshot: page.Snapshot, Reset_: page.Reset, Page: int32(page.Page), Fte: page.FTE}
	// 页面与详情都基于按人去重之后的同一窗口。
	for i, line := range lines {
		item := dailyDisplay(page.Items[i], line.Work, page.Snapshot)
		if key != "" && item.Key != key {
			continue
		}
		if key != "" {
			if err := r.detailFields(item, line.Work); err != nil {
				return nil, err
			}
		}
		out.Items = append(out.Items, item)
	}
	// 详情只允许唯一获权的代表工作。
	if key != "" && len(out.Items) != 1 {
		return nil, roles.ErrForbidden
	}
	return out, r.labelPage(out.Items)
}

// dailyDisplay 显示已投影字段，不把授权源以及工作定位回传客户端。
func dailyDisplay(v RosterView, w per.DailyWork, snapshot string) *api.DailyRosterLine {
	return &api.DailyRosterLine{Key: rosterSeal("daily-line", snapshot, dailyIdentity(w)), Fields: v.Fields, Progress: v.Progress, Multiple: v.Multiple, Reentering: v.Reentering, Support: v.Support}
}
