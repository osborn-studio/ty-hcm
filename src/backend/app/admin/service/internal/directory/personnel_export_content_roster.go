// 普通名册导出复用名册的查看授权、原筛选、排序和粒度，逐行按单份授权核对所选列后输出全部获权行。
package directory

import (
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// rosterExportTag 普通导出行摘要的用途标记，与名册行键和工资行摘要隔离。
const rosterExportTag = "PersonnelRosterExportRow"

// rosterExportColumn 一个可导出列的定义，用途与名册掩码规则一一对应。
type rosterExportColumn struct {
	header string                                // 中文表头
	use    string                                // 授权用途键
	plain  bool                                  // 是否必须原文：引用、期间和种类列不接受掩码
	value  func(*api.PersonnelRosterItem) string // 已按单份授权脱敏的列值
}

// rosterExportColumns 可导出列的白名单；行键和人员版本不是可导出列。
var rosterExportColumns = map[string]rosterExportColumn{
	// 直出列按本行单份授权允许原文或掩码，掩码值保持原样。
	"name":         {header: "姓名", use: "name", plain: true, value: (*api.PersonnelRosterItem).GetName},
	"personNo":     {header: "人员号", use: "personNo", value: (*api.PersonnelRosterItem).GetPersonNo},
	"staffNo":      {header: "工号", use: "staffNo", value: (*api.PersonnelRosterItem).GetStaffNo},
	"company":      {header: "雇主", use: "company", value: (*api.PersonnelRosterItem).GetCompany},
	"employmentNo": {header: "雇佣号", use: "employmentNo", value: (*api.PersonnelRosterItem).GetEmploymentNo},
	"segmentNo":    {header: "段号", use: "segmentNo", value: (*api.PersonnelRosterItem).GetSegmentNo},
	"store":        {header: "归属门店", use: "store", value: (*api.PersonnelRosterItem).GetStore},
	"department":   {header: "部门", use: "department", value: (*api.PersonnelRosterItem).GetDepartment},
	"position":     {header: "岗位", use: "position", value: (*api.PersonnelRosterItem).GetPosition},
	"payGroup":     {header: "工资组", use: "payGroup", value: (*api.PersonnelRosterItem).GetPayGroup},
	"relation":     {header: "任职关系", use: "relation", value: (*api.PersonnelRosterItem).GetRelation},
	"status":       {header: "在职状态", use: "status", value: (*api.PersonnelRosterItem).GetStatus},
	"note":         {header: "备注", use: "note", value: (*api.PersonnelRosterItem).GetNote},
	// 引用、期间和种类列按用途映射，必须原文，用途无权时名册页面已清空该列。
	"caseId":     {header: "原单号", use: "origin", plain: true, value: (*api.PersonnelRosterItem).GetCaseId},
	"revisionNo": {header: "来源修订号", use: "origin", plain: true, value: (*api.PersonnelRosterItem).GetRevisionNo},
	"appliedAt":  {header: "生效时刻", use: "origin", plain: true, value: (*api.PersonnelRosterItem).GetAppliedAt},
	"first":      {header: "有效首日", use: "period", plain: true, value: (*api.PersonnelRosterItem).GetFirst},
	"last":       {header: "有效末日", use: "period", plain: true, value: (*api.PersonnelRosterItem).GetLast},
	"kind":       {header: "种类", use: "status", plain: true, value: (*api.PersonnelRosterItem).GetKind},
}

// rosterExportPlan 已校验并去重的所选列。
type rosterExportPlan struct {
	order  []string // 按请求首次出现顺序排列的列名，决定文件列序
	sorted []string // 按列名排序的列名，决定行摘要的整理顺序
}

// rosterExportCell 一行中一个所选列经单份授权核对后的模式与脱敏值。
type rosterExportCell struct {
	mode  string // 本行单份授权对该列用途给出的模式
	value string // 已脱敏的列值，掩码值保持原样
}

// rosterExportLine 一行普通导出的中间结果。
type rosterExportLine struct {
	cells []string // 按请求列序排列的文本值
	mark  string   // 稳定行摘要
}

// rosterExportContent 普通名册导出：依次完成输入校验、查看与文件资格核对、快照核对，再逐行核对所选列。
func (x *rosterSession) rosterExportContent(s SelfAccess, q *api.PersonnelExportRequest, download bool) (*exportContent, error) {
	query, plan, err := rosterExportInput(q, download)
	if err != nil {
		return nil, err
	}
	// 先核对查看授权、文件资格和快照，任何一步失败都不给出内容。
	if err = x.rosterExportReady(s, query, download); err != nil {
		return nil, err
	}
	// 按原筛选、排序和粒度取全部获权行并逐行核对所选列。
	lines, err := x.rosterExportLines(plan)
	if err != nil {
		return nil, err
	}
	return rosterExportFile(plan, lines, download)
}

// rosterExportInput 普通名册只带名册查询且必须明确选择列；领取时丢弃原瞬时快照和页码，只保留原筛选、排序和粒度。
func rosterExportInput(q *api.PersonnelExportRequest, download bool) (*api.PersonnelRosterQuery, rosterExportPlan, error) {
	// 混入工资查询或缺少名册查询都是坏请求。
	if q.GetRoster() == nil || q.GetPayroll() != nil {
		return nil, rosterExportPlan{}, roles.ErrInvalid
	}
	plan, err := rosterExportSelection(q.GetFields())
	if err != nil {
		return nil, rosterExportPlan{}, err
	}
	// 在副本上处理，不改写服务端保存的原请求。
	query := proto.Clone(q.GetRoster()).(*api.PersonnelRosterQuery)
	if download {
		query.Snapshot, query.Page = "", 0
	}
	return query, plan, nil
}

// rosterExportSelection 校验所选列并按首次出现顺序去重；未选择任何列时没有可输出的内容，属坏请求。
func rosterExportSelection(fields []string) (rosterExportPlan, error) {
	order, err := rosterExportOrder(fields)
	if err != nil {
		return rosterExportPlan{}, err
	}
	// 空选择不形成文件。
	if len(order) == 0 {
		return rosterExportPlan{}, roles.ErrInvalid
	}
	plan := rosterExportPlan{order: order}
	// 摘要按列名整理，与请求列序无关。
	plan.sorted = slices.Clone(order)
	slices.Sort(plan.sorted)
	return plan, nil
}

// rosterExportOrder 逐列核对白名单并按首次出现顺序去重；未知列、行键和人员版本不在白名单内，属坏请求。
func rosterExportOrder(fields []string) ([]string, error) {
	order := make([]string, 0, len(fields))
	// 循环只在内存中逐列核对白名单，不含查询。
	for _, key := range fields {
		// 未知列、行键和人员版本都不可导出。
		if _, known := rosterExportColumns[key]; !known {
			return nil, roles.ErrInvalid
		}
		// 旧协议可以回查受理，但禁止用早先支持的内部列新发或下载文件。
		if _, err := perfile.DailyColumns([]string{key}); err != nil {
			return nil, roles.ErrForbidden
		}
		// 重复列只保留首次出现的位置。
		if !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	return order, nil
}

// rosterExportReady 依次完成查看授权与依赖加载、文件资格核对和快照核对，任何一步失败都不给出内容。
func (x *rosterSession) rosterExportReady(s SelfAccess, query *api.PersonnelRosterQuery, download bool) error {
	// 复用名册的查看授权、组织与核算依赖。
	if err := x.load(s, query); err != nil {
		return err
	}
	// 创建和领取都重验原生成资格，领取另核独立下载资格；范围是全部获权门店和整个观察期。
	if err := x.exportQualified("export", "export_download", x.rosterExportScope(), download); err != nil {
		return err
	}
	// 创建必须出示与当前事实一致的快照；领取按当前事实重算，不再核对原快照。
	if download {
		return nil
	}
	return x.current(true)
}

// rosterExportScope 普通导出的文件资格范围是全部获权门店，带工资组筛选时只要求该工资组，业务日覆盖整个观察期。
func (x *rosterSession) rosterExportScope() exportScope {
	scope := exportScope{stores: map[string]string{}, span: x.span}
	// 循环只在内存中登记已获权门店，不含查询。
	for store := range x.stores {
		scope.stores[store] = x.query.PayGroup
	}
	return scope
}

// rosterExportLines 按原筛选、排序和粒度取全部获权行，逐行核对单份授权列许可并取值。
func (x *rosterSession) rosterExportLines(plan rosterExportPlan) ([]rosterExportLine, error) {
	// 与名册分页共用同一可见性、排序和粒度去重，只是不分页。
	query := per.RosterQuery{Stores: x.stores, Desc: x.query.Descending, Grain: x.query.Grain}
	page, err := query.SelectAll(x.items(""))
	if err != nil {
		return nil, err
	}
	lines := make([]rosterExportLine, 0, len(page.Keys))
	// 循环只在内存中逐行处理已加载的获权行，不含查询。
	for _, key := range page.Keys {
		// 逐行核对单份授权列许可，任一列无权即整份拒绝。
		line, err := rosterExportRow(x.rows[key], plan)
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// rosterExportRow 逐行按本行的单份授权核对所选列并取值；任一列无权即拒绝整份导出，不借用其他授权的字段。
func rosterExportRow(line *rosterLine, plan rosterExportPlan) (rosterExportLine, error) {
	// 先按列名顺序核对并取值，使摘要与请求列序无关。
	values, err := rosterExportValues(line, plan.sorted)
	if err != nil {
		return rosterExportLine{}, err
	}
	out := rosterExportLine{mark: rosterExportMark(line, plan.sorted, values)}
	// 循环只按请求列序重排已核对的值，决定文件列序。
	for _, key := range plan.order {
		out.cells = append(out.cells, values[key].value)
	}
	return out, nil
}

// rosterExportValues 按列名顺序逐列核对单份授权列许可：引用、期间和种类列必须原文，直出列允许掩码，其余无权。
func rosterExportValues(line *rosterLine, keys []string) (map[string]rosterExportCell, error) {
	values := map[string]rosterExportCell{}
	// 循环只逐列核对本行的单份授权，不含查询。
	for _, key := range keys {
		column := rosterExportColumns[key]
		// 按列的用途读取本行单份授权给出的模式。
		mode := line.permit.mode(column.use)
		// 无权用途不得进入文件，也不得借其他授权补齐。
		if mode != "read" && (column.plain || mode != "masked") {
			return nil, roles.ErrForbidden
		}
		// 页面可能通过另一职责看到原文。导出仍按单份用途脱敏，旧掩码不重复处理。
		value := column.value(line.output)
		if mode == "masked" && line.view.mode(column.use) == "read" {
			value = perstore.RosterField(value, mode)
		}
		values[key] = rosterExportCell{mode: mode, value: value}
	}
	return values, nil
}

// rosterExportMark 行摘要覆盖内部行身份、观察首日、人员版本和所选列的值与用途；不含行键、授权代次、登录和未选列。
func rosterExportMark(line *rosterLine, keys []string, values map[string]rosterExportCell) string {
	cells := make([][3]string, 0, len(keys))
	// 循环只按列名顺序整理已核对的所选列，不读取未选列。
	for _, key := range keys {
		cells = append(cells, [3]string{key, values[key].mode, values[key].value})
	}
	return orgDigest(rosterExportTag, line.item.Store, line.item.Person, line.item.Employment, line.item.Segment, line.day, line.output.Version, cells)
}

// rosterExportFile 创建时按请求列序生成单表“当前名册”并给出每行摘要；领取时不重新生成文件，只保留按当前授权重算的摘要。
func rosterExportFile(plan rosterExportPlan, lines []rosterExportLine, download bool) (*exportContent, error) {
	out := &exportContent{marks: make([]string, 0, len(lines))}
	rows := make([][]string, 0, len(lines))
	// 循环只在内存中整理已核对的行，摘要顺序与文件行一致，不含查询。
	for _, line := range lines {
		out.marks, rows = append(out.marks, line.mark), append(rows, line.cells)
	}
	// 领取只需按当前授权重算的行摘要，不重新生成文件。
	if download {
		return out, nil
	}
	// 创建时按请求列序写出单表“当前名册”。
	raw, err := perfile.RosterWorkbook(rosterExportHeader(plan.order), rows)
	if err != nil {
		return nil, err
	}
	out.raw = raw
	return out, nil
}

// rosterExportHeader 按请求列序给出中文表头。
func rosterExportHeader(order []string) []string {
	header := make([]string, 0, len(order))
	// 循环只读取白名单中已校验的列定义。
	for _, key := range order {
		header = append(header, rosterExportColumns[key].header)
	}
	return header
}
