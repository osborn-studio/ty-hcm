// 正式工资名册的签发与领取：按原条件重新取数并核对整组，创建时另生成全量工作簿。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// payrollExportContent 正式工资名册：按原条件重新核对整组和文件资格，创建时另生成全量工作簿，领取只重算行摘要。
func (x *rosterSession) payrollExportContent(s SelfAccess, q *api.PersonnelExportRequest, download bool) (*exportContent, error) {
	query, err := payrollExportInput(q, download)
	if err != nil {
		return nil, err
	}
	b := &payrollBatch{rosterSession: x, request: query}
	// 条件、授权与依赖先行固定，任何一步失败都不返回结果。
	if err = b.open(s); err != nil {
		return nil, err
	}
	// 创建和领取都重验原签发资格，领取另核独立下载资格；范围是能见本组切片的全部门店和整个工资月。
	if err = x.exportQualified("payroll_issue", "payroll_download", b.payrollExportScope(), download); err != nil {
		return nil, err
	}
	return b.exportIssue(download)
}

// payrollExportInput 正式工资名册只带工资查询且不允许选择列；领取时丢弃原瞬时快照和页码，不改写服务端保存的原请求。
func payrollExportInput(q *api.PersonnelExportRequest, download bool) (*api.PersonnelPayrollQuery, error) {
	// 混入名册查询、缺少工资查询或自带所选列都是坏请求。
	if q.GetPayroll() == nil || q.GetRoster() != nil || len(q.GetFields()) > 0 {
		return nil, roles.ErrInvalid
	}
	// 在副本上处理，不改写服务端保存的原请求。
	query := proto.Clone(q.GetPayroll()).(*api.PersonnelPayrollQuery)
	if download {
		query.Snapshot, query.Page = "", 0
	}
	return query, nil
}

// exportIssue 取数和逐片计算与预览共用同一计算方，再按稳定键排序；只有整组仍可签发才给出内容。
func (b *payrollBatch) exportIssue(download bool) (*exportContent, error) {
	if err := b.calculate(); err != nil {
		return nil, err
	}
	totals, err := b.conclude()
	if err != nil {
		return nil, err
	}
	// 主核算、整组可见性和资料问题任一不满足都不能形成或领取正式文件。
	if err = b.issuable(); err != nil {
		return nil, err
	}
	// 领取只按当前授权与依赖重算每片行摘要，不重新生成文件，也不重写切片。
	if download {
		return &exportContent{marks: payrollExportMarks(b)}, nil
	}
	return b.exportWorkbook(totals)
}

// exportWorkbook 创建时签发真实快照：须与请求出示的预览快照一致，再按全部获权行生成完整工作簿。
func (b *payrollBatch) exportWorkbook(t perroll.Totals) (*exportContent, error) {
	if err := b.stamp(t); err != nil {
		return nil, err
	}
	// 快照必须真实出示，且与本次整组重算的凭据一致；条件、依赖或事实变化即视为陈旧。
	if b.request.Snapshot == "" {
		return nil, roles.ErrConflict
	}
	if err := b.matched(); err != nil {
		return nil, err
	}
	// 文件只取同一批已排序的全部获权行，不受页码和页大小限制。
	raw, err := perfile.PayrollWorkbook(b.exportReport(t))
	if err != nil {
		return nil, err
	}
	return &exportContent{raw: raw, marks: payrollExportMarks(b), payroll: b}, nil
}

// exportReport 沿用预览的统计、结论、问题和快照，只把分页行换成全部获权行。
func (b *payrollBatch) exportReport(t perroll.Totals) *api.PersonnelPayrollReply {
	report := b.answer(t)
	// 另建切片承载全部获权行，不与整组上下文共用底层数组。
	report.Items = append(make([]*api.PersonnelPayrollRow, 0, len(b.items)), b.items...)
	return report
}

// payrollExportMarks 每片行摘要取计算方冻结的行摘要，顺序随已排序的获权行。
func payrollExportMarks(b *payrollBatch) []string {
	marks := make([]string, 0, len(b.items))
	// 循环只在内存中读取已冻结的行摘要，不含查询。
	for _, row := range b.items {
		marks = append(marks, row.Digest)
	}
	return marks
}

// issuable 只有当前登录账套主核算、整组完整可见且无资料问题的获权行才能签发或领取正式文件。
func (b *payrollBatch) issuable() error {
	// 汇总账套只提供核对，隐藏缺口说明查看范围不全，均属资格不足。
	if b.target != b.Actor.BookID || b.incomplete {
		return roles.ErrForbidden
	}
	// 资料问题、待核行或空组不能形成可采用文件。
	if len(b.issues) > 0 || len(b.items) == 0 {
		return roles.ErrConflict
	}
	return nil
}

// payrollExportScope 工资文件的资格范围是能见本组切片的全部门店和工资组，业务日覆盖整个工资月。
func (b *payrollBatch) payrollExportScope() exportScope {
	scope := exportScope{stores: map[string]string{}, span: b.span}
	// 循环只在内存中汇总可能命中的门店，不把工资组授权扩大至全店。
	for _, p := range b.permits {
		// 工资组与本组不同的授权不会命中任何切片。
		if p.Row.Group == "" || p.Row.Group == b.request.PayGroup {
			scope.stores[p.Row.Key] = b.request.PayGroup
		}
	}
	return scope
}
