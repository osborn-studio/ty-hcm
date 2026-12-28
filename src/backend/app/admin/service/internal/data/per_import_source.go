// 新版导入在原件事务中核对物理行并登记限时问题清单。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OriginalRows 同一模板、上传人和全件摘要必须同时匹配，不能把重传件当作原预检。
func (b *ImportSource) OriginalRows(tx *ent.Tx, p UploadPlan, layout perfile.ImportLayout) ([]perfile.Row, error) {
	if b == nil || tx == nil || b.tx != tx || b.row == nil || b.plan != p || b.Ticket != ticket(b.row) || p.Category != "IMPORT" {
		return nil, roles.ErrConflict
	}
	return layout.CheckSheet(b.Sheet)
}

// SaveIssues 报告属于上传者和本次命令，受理前没有人员单，禁止借用首行员工的用途。
func (b *ImportSource) SaveIssues(ctx context.Context, company string, rows []perfile.Row) (SecretRef, error) {
	if b == nil || len(rows) != len(b.Sheet.Rows)-1 {
		return SecretRef{}, roles.ErrInvalid
	}
	for i, row := range rows {
		if row.Line != i+2 {
			return SecretRef{}, roles.ErrInvalid
		}
	}
	// 行列错误和改法只由模板的安全字典生成。
	p := b.plan
	u := SecretUse{Tenant: p.Tenant, Book: p.Book, Command: p.Command, Company: company}
	return b.saveReport(ctx, u, rows, perfile.ImportLayout(b.Sheet.Name).Report)
}
