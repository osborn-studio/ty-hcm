// 导入工作簿的上传与归单分属两个命令。普通附件仍限定上传者原账套。
package data

import (
	"context"
	"slices"

	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// canAdopt 同账套上传用途沿用原规则，业务副本须由同一企业已经受理的子命令承接。
func (b *ImportSource) canAdopt(ctx context.Context, lines []int, u SecretUse) bool {
	if b.row == nil || b.plan.Category != "IMPORT" || b.plan.Tenant != u.Tenant || b.Ticket != ticket(b.row) {
		return false
	}
	if b.plan.belongs(u) {
		return true
	}
	if u.Command == b.plan.Command || u.Book < 1 || u.Case < 1 || u.Subject == "" || u.Company == "" {
		return false
	}
	// 只以实际业务行校验本账套的挂件，不将上传命令改挂业务账套。
	rows, err := b.tx.HcmPerImportLine.Query().Where(l.TenantID(u.Tenant), l.BookID(u.Book), l.SourceBookID(u.Book), l.CompanyKey(u.Company), l.SubjectKey(u.Subject),
		l.CommandID(u.Command), l.CaseID(u.Case), l.StateIn("DRAFT", "PENDING", "ACCEPTED"), l.RevisionIDNotNil()).All(ctx)
	if err != nil || len(rows) != 1 || !slices.Contains(lines, int(rows[0].RowNo)) {
		return false
	}
	return b.destination(ctx, u, rows[0].AttemptKey, *rows[0].RevisionID)
}

// destination 确认原命令与原修订确属当前业务账套、原尝试和单据。
func (b *ImportSource) destination(ctx context.Context, u SecretUse, attempt string, revision int64) bool {
	ok, err := b.tx.HcmCommand.Query().Where(c.ID(u.Command), c.TenantID(u.Tenant), c.BookID(u.Book), c.RequestKey(attempt), c.ActionCodeHasPrefix("PER_"),
		c.OutcomeIn("ACCEPTED", "COMPLETED"), c.ResultRefNEQ("")).Exist(ctx)
	if err != nil || !ok {
		return false
	}
	// 修订自始归属应与接收资料用途的原单一致。
	ok, err = b.tx.HcmRevision.Query().Where(r.ID(revision), r.TenantID(u.Tenant), r.BookID(u.Book), r.CaseID(u.Case)).Exist(ctx)
	return ok && err == nil
}
