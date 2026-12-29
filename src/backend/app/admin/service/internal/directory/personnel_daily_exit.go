// 已离职页签按代表工作回查当前确认的离职单，不通过另一家公司或历史安排补值。
package directory

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	cut "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dailyExitFields 只按本页实际获权的工作批量查原因，日期和原因各自核权。
func (r *dailyRead) dailyExitFields(lines []per.DailyLine, items []*api.DailyRosterLine) error {
	jobs := map[int64]int{}
	// 同一行绑定的工作与门店矩阵必须吻合。
	for i, line := range lines {
		w := line.Work
		a, j := r.rows[dailyIdentity(w)], r.jobs[w.Segment]
		v, ok := r.versions.Resolve(a.Company, a.Org)
		if !ok || j == nil || !w.Confirmed || a.Request.State != "EXIT" {
			continue
		}
		// 已授权日期列才展示实际最后工作日。
		if _, visible := items[i].Fields["date"]; visible {
			items[i].Fields["lastDay"] = w.LastDay
		}
		// 使用名册自身的授权，不借用离职办理权限。
		if a.detailReadable(w.Root, v.Matrix, "exitReason") {
			jobs[j.ID] = i
		}
	}
	return r.dailyExitReasons(jobs, lines, items)
}

// dailyExitReasons 只认仍有效的确认安排，已替代、已撤销和跨公司调出均不猜测原因。
func (r *dailyRead) dailyExitReasons(jobs map[int64]int, lines []per.DailyLine, items []*api.DailyRosterLine) error {
	if len(jobs) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(jobs))
	cuts, err := r.Tx.HcmPerExitCurrent.Query().Where(cut.TenantID(r.access.q.Tenant), cut.BookID(r.Actor.BookID), cut.EmploymentIDIn(ids...), cut.State("CONFIRMED"), cut.ClosedAtIsNil()).All(r.ctx)
	if err != nil {
		return err
	}
	// 改期或更正以有效截止为准，原因沿用被确认的原修订。
	revisions := map[int64]int{}
	for _, c := range cuts {
		i := jobs[c.EmploymentID]
		if c.LastDay.Format(time.DateOnly) == lines[i].Work.LastDay {
			revisions[c.RevisionID] = i
		}
	}
	return r.dailyExitLabels(revisions, lines, items)
}

// dailyExitLabels 核对冻结雇佣号和公司，仅读取离职原因类别。
func (r *dailyRead) dailyExitLabels(revisions map[int64]int, lines []per.DailyLine, items []*api.DailyRosterLine) error {
	if len(revisions) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(revisions))
	rows, err := r.Tx.HcmRevision.Query().Where(rev.TenantID(r.access.q.Tenant), rev.BookID(r.Actor.BookID), rev.IDIn(ids...), rev.FormKey("exit")).Select(rev.FieldID, rev.FieldPayload).All(r.ctx)
	if err != nil {
		return err
	}
	// 实际单据和当前行必须来自同一工作，不能以说明代替原因。
	for _, row := range rows {
		i := revisions[row.ID]
		w := lines[i].Work
		var body approvalPayload
		if json.Unmarshal(row.Payload, &body) != nil || body.Term == nil || body.Term.Axis != "EXIT" || body.Term.Job != w.Job || body.Term.Company != r.rows[dailyIdentity(w)].Company {
			return roles.ErrConflict
		}
		// 只有已知原因码才有显示值。
		if reason := exitReasonLabel(body.Term.Value); reason != "" {
			items[i].Fields["exitReason"] = reason
		}
	}
	return nil
}
