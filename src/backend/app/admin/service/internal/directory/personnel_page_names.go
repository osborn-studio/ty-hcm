// 花名册在筛选、计数后批量补齐显示名，导出沿用相同投影。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"maps"
	"time"
)

// pageKeys 只接收已通过资料矩阵的字段。
func pageKeys(m map[string]string) data.NameKeys {
	return data.NameKeys{Company: m["company"], Store: m["store"], Department: m["department"], Position: m["position"], PayGroup: m["payGroup"], Worksite: m["worksite"], Relation: m["relation"]}
}

// pageLabels 缺少权限时连名称键一起删除。
func pageLabels(fields map[string]string, n data.NameKeys) map[string]string {
	out := map[string]string{"company": n.Company, "store": n.Store, "department": n.Department, "position": n.Position, "payGroup": n.PayGroup, "worksite": n.Worksite, "relation": n.Relation}
	maps.DeleteFunc(out, func(k, _ string) bool { _, ok := fields[k]; return !ok })
	// 员工状态和查询使用相同编号，展示用中文。
	if v, ok := fields["status"]; ok {
		out["status"] = dailyStatus(v)
	}
	return out
}

// labels 一次处理代表行和支援店。
func (r *dailyRead) labels(keys []data.NameKeys) ([]data.NameKeys, error) {
	day, err := time.Parse(time.DateOnly, r.span.From)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	return data.LoadPersonnelNames(r.ctx, r.Tx.Client(), data.NameBatch{Tenant: r.Actor.TenantID, Book: r.Actor.BookID, Day: day, Rows: keys})
}

// labelPage 支援店单独保留顺序。
func (r *dailyRead) labelPage(items []*api.DailyRosterLine) error {
	var keys []data.NameKeys
	for _, row := range items {
		keys = append(keys, pageKeys(row.Fields))
		for _, store := range row.Support {
			keys = append(keys, data.NameKeys{Store: store})
		}
	}
	labels, err := r.labels(keys)
	if err != nil {
		return err
	}
	// 只给获权的行回填名称。
	for _, row := range items {
		row.Names = pageLabels(row.Fields, labels[0])
		labels = labels[1:]
		for range row.Support {
			row.SupportNames = append(row.SupportNames, labels[0].Store)
			labels = labels[1:]
		}
	}
	return nil
}

// labelLines 正式文件重验时复用锁内目录。
func (p ExportProjection) labelLines(list per.DailyList) error {
	if p.label == nil {
		return nil
	}
	return p.label(list.Lines)
}

// labelExport 不修改原始工作和授权依据，只对文件副本替换显示值。
func (r *dailyRead) labelExport(lines []per.DailyLine) error {
	keys := make([]data.NameKeys, len(lines))
	for i, row := range lines {
		keys[i] = pageKeys(row.Work.Fields)
	}
	labels, err := r.labels(keys)
	if err != nil {
		return err
	}
	// 冻结与下载校验都覆盖实际导出的中文值。
	for i, row := range lines {
		fields := maps.Clone(row.Work.Fields)
		maps.Copy(fields, pageLabels(fields, labels[i]))
		lines[i].Work.Fields = fields
	}
	return nil
}
