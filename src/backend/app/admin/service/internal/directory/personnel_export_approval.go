// 导出受理的授权复核：同步受理阶段只重验查看、签发动作、快照并取全量稳定行摘要，工作簿严格交由后台经 exportContentFor 生成。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportApproval 按导出种类重验原请求并给出全量稳定行摘要；受理阶段不生成工作簿，独立下载资格不参与受理。
func (x *rosterSession) exportApproval(s SelfAccess, q *api.PersonnelExportRequest) ([]string, error) {
	switch q.GetKind() {
	case "EXPORT":
		return x.rosterExportApproval(s, q)
	case "PAYROLL":
		return x.payrollExportApproval(s, q)
	}
	// 未知类型或缺少类型都是坏请求。
	return nil, roles.ErrInvalid
}

// rosterExportApproval 普通名册受理复用内容方的输入校验、查看与原生成资格核对及快照核对，再按文件行序取全部获权行的摘要。
func (x *rosterSession) rosterExportApproval(s SelfAccess, q *api.PersonnelExportRequest) ([]string, error) {
	query, plan, err := rosterExportInput(q, false)
	if err != nil {
		return nil, err
	}
	// 受理与创建同口径重验查看授权、原生成资格和当前快照；受理不核独立下载资格。
	if err = x.rosterExportReady(s, query, false); err != nil {
		return nil, err
	}
	// 按原筛选、排序和粒度取全部获权行并逐行核对所选列，任何一列无权即整份拒绝。
	lines, err := x.rosterExportLines(plan)
	if err != nil {
		return nil, err
	}
	return rosterExportMarks(lines), nil
}

// rosterExportMarks 按与文件行一致的顺序取出各行已核对的稳定摘要，供受理冻结并由后台生成时比对。
func rosterExportMarks(lines []rosterExportLine) []string {
	marks := make([]string, 0, len(lines))
	// 循环只在内存中读取已核对的行摘要，不含查询。
	for _, line := range lines {
		marks = append(marks, line.mark)
	}
	return marks
}

// payrollExportApproval 工资名册受理复用内容方的条件校验和整组入口：固定条件、授权与依赖后只重验原签发资格。
func (x *rosterSession) payrollExportApproval(s SelfAccess, q *api.PersonnelExportRequest) ([]string, error) {
	query, err := payrollExportInput(q, false)
	if err != nil {
		return nil, err
	}
	b := &payrollBatch{rosterSession: x, request: query}
	// 条件、授权与依赖先行固定，任何一步失败都不返回结果。
	if err = b.open(s); err != nil {
		return nil, err
	}
	// 受理只重验原签发资格，不核独立下载资格；范围是能见本组切片的全部门店和整个工资月。
	if err = x.exportQualified("payroll_issue", "payroll_download", b.payrollExportScope(), false); err != nil {
		return nil, err
	}
	return b.exportApprovalMarks()
}

// exportApprovalMarks 受理阶段依次完成取数、结论、可采用核对和快照核对，只给出全量行摘要，不生成工作簿也不重写切片。
func (b *payrollBatch) exportApprovalMarks() ([]string, error) {
	if err := b.calculate(); err != nil {
		return nil, err
	}
	totals, err := b.conclude()
	if err != nil {
		return nil, err
	}
	// 主核算、整组可见性和资料问题任一不满足都不能受理正式文件。
	if err = b.issuable(); err != nil {
		return nil, err
	}
	// 快照必须真实出示，且与本次整组重算的凭据一致；条件、依赖或事实变化即视为陈旧。
	if err = b.exportSnapshot(totals); err != nil {
		return nil, err
	}
	return payrollExportMarks(b), nil
}

// exportSnapshot 按本次整组重算签发快照，并要求原请求真实出示且与之一致的凭据。
func (b *payrollBatch) exportSnapshot(t perroll.Totals) error {
	if err := b.stamp(t); err != nil {
		return err
	}
	// 缺少快照的请求不能受理正式文件。
	if b.request.Snapshot == "" {
		return roles.ErrConflict
	}
	return b.matched()
}
