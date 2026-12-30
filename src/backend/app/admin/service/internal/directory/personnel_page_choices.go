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
	if r.canRehire(line) {
		row.Actions = append(row.Actions, "REHIRE")
	}
}

// canRehire 列表和详情按同一工作、当日和发单范围重建返聘资格。
func (r *dailyRead) canRehire(line per.DailyLine) bool {
	a := r.rows[dailyIdentity(line.Work)]
	return a.Request.State == "EXIT" && !line.Reentering && r.basis.Today == r.span.From && r.access.matchStoreKey(fmt.Sprint(a.Org), "entry")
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

// exportChoices 对整份已授权结果归集列，待入职空白列沿用受理规则。
func (r *dailyRead) exportChoices(list per.DailyList) ([]string, []string) {
	grants := r.filePermits("export")
	covered := r.coveredStores(r.dailyScope(list), grants)
	if len(covered) == 0 {
		return nil, nil
	}
	counts := map[string]int{}
	// 只读已经过筛选的代表行与授权，不读取手机号和原件。
	for _, line := range list.Lines {
		w := line.Work
		k := dailyIdentity(w)
		if !covered[r.rows[k].Work.Fields["store"]] {
			continue
		}
		for field := range w.ExportFields() {
			counts[field]++
		}
		if r.canExportPhone(k, grants) {
			counts["phone"]++
		}
	}
	return exportSets(counts, len(list.Lines))
}

// exportSets 无权列不进入任一列表，部分授权不能直接提交。
func exportSets(counts map[string]int, total int) ([]string, []string) {
	var full, partial []string
	for _, k := range []string{"name", "staffNo", "company", "department", "store", "position", "relation", "status", "date", "payGroup", "phone"} {
		if counts[k] == 0 {
			continue
		}
		if counts[k] == total {
			full = append(full, k)
		} else {
			partial = append(partial, k)
		}
	}
	return full, partial
}

// canExportPhone 与导出受理共用原工作、门店及资料版本。
func (r *dailyRead) canExportPhone(k string, grants []filePermit) bool {
	a := r.rows[k]
	v, ok := r.versions.Resolve(a.Company, a.Org)
	return ok && r.basis.phoneOwners[k].job > 0 && a.withFileGrants(grants).allowsPhone(v.Matrix, false)
}
