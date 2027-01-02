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
		if in.AccessOnly {
			return x.checkDetail(s, in)
		}
		r, err := x.readDay(s, q, vault)
		if err != nil {
			return nil, err
		}
		r.input = in
		return r.pageFor(q, in.Key)
	})
}

// currentPage 按当前权限重算这一页。带行键时名册必须和打开详情时相同，否则提示重新打开。
func (r *dailyRead) currentPage(q per.DailyQuery, key string) (DailyPage, per.DailyList, error) {
	page, err := r.basis.Page(q)
	if err != nil {
		return DailyPage{}, per.DailyList{}, err
	}
	if key != "" && q.Snapshot != page.Snapshot {
		return DailyPage{}, per.DailyList{}, roles.ErrConflict
	}
	// 依同一快照还原当前页代表工作。
	list, _, err := r.basis.currentList(q)
	if err != nil {
		return DailyPage{}, per.DailyList{}, err
	}
	r.active = list.Active
	return page, list, nil
}

// pageFor 对代表行生成只在当前登录、快照内有效的标记。
func (r *dailyRead) pageFor(q per.DailyQuery, key string) (*api.DailyRosterReply, error) {
	page, list, err := r.currentPage(q, key)
	if err != nil {
		return nil, err
	}
	out, err := r.pageItems(page, list, q, key)
	// 离职原因只供已离职页签，本人详情和导出不沿用本次权限。
	if err == nil && key == "" && q.Tab == "EXITED" {
		err = r.dailyExitFields(list.Window(page.Page, q.Size), out.Items)
	}
	return out, err
}

// pageItems 不可把另一页的行键拿到当前条件下读详情。
func (r *dailyRead) pageItems(page DailyPage, list per.DailyList, q per.DailyQuery, key string) (*api.DailyRosterReply, error) {
	lines := list.Window(page.Page, q.Size)
	out := &api.DailyRosterReply{Day: list.Day, Total: int32(page.Total), Jobs: int32(page.Jobs), Segments: int32(page.Segments), Snapshot: page.Snapshot, Reset_: page.Reset, Page: int32(page.Page), Fte: page.FTE}
	// 详情按同页获权的工作键重验。
	if key != "" {
		return r.selectedDetail(page, lines, key, out)
	}
	for i, line := range lines {
		row := dailyDisplay(page.Items[i], line.Work, page.Snapshot)
		r.lineButtons(row, line)
		out.Items = append(out.Items, row)
	}
	out.ExportFields, out.PartialExportFields = r.exportChoices(list)
	return out, r.labelChoices(out, q)
}

// dailyDisplay 显示已投影字段，不把授权源以及工作定位回传客户端。
func dailyDisplay(v RosterView, w per.DailyWork, snapshot string) *api.DailyRosterLine {
	return &api.DailyRosterLine{Key: rosterSeal("daily-line", snapshot, dailyIdentity(w)), Fields: v.Fields, Progress: v.Progress, Multiple: v.Multiple, Reentering: v.Reentering, Support: v.Support}
}
