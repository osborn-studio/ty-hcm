// 花名册选项、入口和导出范围只消费同一次日查询的已授权工作。
package directory

import (
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
)

// lineButtons 已离职工作仅限有原店入职权限且未在重入者。
func (r *dailyRead) lineButtons(row *api.DailyRosterLine, line per.DailyLine) {
	w := line.Work
	if w.Kind == "ENTRY" {
		row.CaseId = fmt.Sprint(r.pending[w.ID].CaseID)
		row.Actions = []string{"VIEW_ENTRY"}
		return
	}
	row.Actions = []string{"DETAIL"}
	// 原单办理时再次核对当前授权。
	a := r.rows[dailyIdentity(w)]
	if a.Request.State == "EXIT" && !line.Reentering && r.basis.Today == r.span.From && r.access.matchStoreKey(fmt.Sprint(a.Org), "entry") {
		row.Actions = append(row.Actions, "REHIRE")
	}
}

// dailyStatus 原状态编号保留在 fields 中。
func dailyStatus(key string) string {
	switch key {
	case "REGULAR":
		return "正式"
	case "PROBATION":
		return "试用期"
	case "待入职", "已离职", "待离职", "正式", "试用期":
		return key
	}
	return data.MissingName
}

// labelChoices 合并选项和本页工作，一次批量解析名称。
func (r *dailyRead) labelChoices(out *api.DailyRosterReply, q per.DailyQuery) error {
	q.Day = out.Day
	rows := slices.Clone(out.Items)
	out.Filters = map[string]*api.DailyOptions{}
	// 每个不同的编号仅需一个名称。
	for k, set := range q.DailyFilters(r.basis.Works) {
		for id := range set {
			rows = append(rows, &api.DailyRosterLine{Fields: map[string]string{k: id}})
		}
	}
	if err := r.labelPage(rows); err != nil {
		return err
	}
	// 选项不进入名册和计数。
	fillOptions(out, rows[len(out.Items):])
	return nil
}

// fillOptions 同一筛选列共用一个映射。
func fillOptions(out *api.DailyRosterReply, rows []*api.DailyRosterLine) {
	for _, row := range rows {
		for k, id := range row.Fields {
			if out.Filters[k] == nil {
				out.Filters[k] = &api.DailyOptions{Options: map[string]string{}}
			}
			out.Filters[k].Options[id] = row.Names[k]
		}
	}
}

// exportChoices 文件动作覆盖所有命中门店后，取授权列交集。
func (r *dailyRead) exportChoices(list per.DailyList) []string {
	if r.fileAllowed("export", r.dailyScope(list)) != nil {
		return nil
	}
	keys := []string{"name", "staffNo", "company", "department", "store", "position", "relation", "status", "date", "payGroup", "phone"}
	grants := r.filePermits("export")
	// 手机另核独立资料授权，不取原文。
	for _, line := range list.Lines {
		w := line.Work
		fields := w.Display()
		if slices.Contains(keys, "phone") && r.canExportPhone(w, grants) {
			fields["phone"] = ""
		}
		keys = slices.DeleteFunc(keys, func(k string) bool { _, ok := fields[k]; return !ok })
	}
	return keys
}

// canExportPhone 与导出受理共用原工作、门店及资料版本。
func (r *dailyRead) canExportPhone(w per.DailyWork, grants []filePermit) bool {
	k := dailyIdentity(w)
	a := r.rows[k]
	v, ok := r.versions.Resolve(a.Company, a.Org)
	return ok && r.basis.phoneOwners[k].job > 0 && a.withFileGrants(grants).allowsPhone(v.Matrix, false)
}
