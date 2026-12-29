// 人事页面在字段授权后，按同一企业账套与业务日批量补名称。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	pos "go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"strconv"
	"strings"
	"time"
)

// NameKeys 输入为获权编号，输出为同一行各项显示名。
type NameKeys struct {
	Company    string // 公司
	Store      string // 门店
	Department string // 部门
	Position   string // 核准岗位
	PayGroup   string // 工资组
	Worksite   string // 工作地点
	Relation   string // 用工类型
}

// NameBatch 仅接收已核范围，事务内传 tx.Client()。
type NameBatch struct {
	Tenant uint32     // 企业
	Book   int64      // 当前账套
	Day    time.Time  // 查询日
	Rows   []NameKeys // 按页面顺序排列
}

// MissingName 是有权但名称缺失时的统一显示值。
const MissingName = "名称未设置"

// LoadPersonnelNames 每批读取一次目录和两次数据库，结果与输入等长同序。
func LoadPersonnelNames(ctx context.Context, db *ent.Client, q NameBatch) ([]NameKeys, error) {
	if db == nil || q.Tenant == 0 || q.Book <= 0 || q.Day.IsZero() {
		return nil, roles.ErrInvalid
	}
	c, err := scopecatalog.Load(q.Tenant, q.Book)
	if err != nil {
		return nil, err
	}
	// 组织和岗位独立查找，不能用组织名称替代岗位。
	units, err := q.organizations(ctx, db)
	if err != nil {
		return nil, err
	}
	jobs, err := q.positions(ctx, db)
	if err != nil {
		return nil, err
	}
	return q.resolve(units, jobs, catalogLabels(c.PayGroups), catalogLabels(c.Worksites)), nil
}

// resolve 将同一批核准来源映射回原始行序。
func (q NameBatch) resolve(units, jobs, groups, sites personnelLabels) []NameKeys {
	out := make([]NameKeys, len(q.Rows))
	// 仅做内存映射，不读取人员资料。
	for i, r := range q.Rows {
		out[i] = NameKeys{units.name(r.Company), units.name(r.Store), units.name(r.Department), jobs.name(r.Position), groups.name(r.PayGroup), sites.name(r.Worksite), relationLabels.name(strings.ToUpper(r.Relation))}
	}
	return out
}

// personnelLabels 按规范十进制编号或业务编码检索。
type personnelLabels map[string]string

// relationLabels 兼容原稿和正式雇佣的类型标识。
var relationLabels = personnelLabels{"FULL": "全职", "FULL_TIME": "全职", "PART": "兼职工", "PART_TIME": "兼职工", "INTERN": "实习", "LABOR": "劳务", "全职": "全职", "兼职": "兼职工", "兼职工": "兼职工", "实习": "实习", "劳务": "劳务"}

// name 缺少名称时不暴露编号。
func (l personnelLabels) name(key string) string {
	if key == "" || strings.TrimSpace(l[key]) == "" {
		return MissingName
	}
	return l[key]
}

// catalogLabels 提取当前账套已验重的名称。
func catalogLabels(rows []scopecatalog.Label) personnelLabels {
	out := personnelLabels{}
	for _, v := range rows {
		out[v.ID] = v.Name
	}
	return out
}

// organizations 在业务日期的半开区间内选组织版本。
func (q NameBatch) organizations(ctx context.Context, db *ent.Client) (personnelLabels, error) {
	keys := []string{}
	for _, r := range q.Rows {
		keys = append(keys, r.Company, r.Store, r.Department)
	}
	day := time.Date(q.Day.Year(), q.Day.Month(), q.Day.Day(), 0, 0, 0, 0, time.UTC)
	rows, err := db.HcmOrgVersion.Query().Where(org.TenantID(int64(q.Tenant)), org.ValidFromLTE(day), org.Or(org.ValidUntilIsNil(), org.ValidUntilGT(day)),
		org.Or(org.OrgIDIn(nameIDs[int64](keys)...), org.CodeIn(keys...))).Select(org.FieldName, org.FieldOrgID, org.FieldCode).All(ctx)
	if err != nil {
		return nil, err
	}
	out := personnelLabels{}
	// 正式编号优先于同名的编码。
	for _, v := range rows {
		out[v.Code] = v.Name
	}
	for _, v := range rows {
		out[strconv.FormatInt(v.OrgID, 10)] = v.Name
	}
	return out, nil
}

// positions 只查本企业的正式岗位，保留已停用历史岗位的名称。
func (q NameBatch) positions(ctx context.Context, db *ent.Client) (personnelLabels, error) {
	keys := []string{}
	for _, r := range q.Rows {
		keys = append(keys, r.Position)
	}
	rows, err := db.Position.Query().Where(pos.TenantID(q.Tenant), pos.DeletedAtIsNil(), pos.Or(pos.IDIn(nameIDs[uint32](keys)...), pos.CodeIn(keys...))).Select(pos.FieldID, pos.FieldName, pos.FieldCode).All(ctx)
	if err != nil {
		return nil, err
	}
	out := personnelLabels{}
	// 只选取具名岗位，不将空指针转成文本。
	for _, v := range rows {
		if v.Code != nil && v.Name != nil {
			out[*v.Code] = *v.Name
		}
	}
	for _, v := range rows {
		if v.Name != nil {
			out[strconv.FormatUint(uint64(v.ID), 10)] = *v.Name
		}
	}
	return out, nil
}

// nameIDs 跳过业务字符串及会被截短的数字。
func nameIDs[T int64 | uint32](keys []string) []T {
	var ids []T
	for _, key := range keys {
		id, err := strconv.ParseInt(key, 10, 64)
		if err == nil && id > 0 && int64(T(id)) == id {
			ids = append(ids, T(id))
		}
	}
	return ids
}
