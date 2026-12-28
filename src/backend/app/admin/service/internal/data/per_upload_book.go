// 导入原批只在授权的预检或单人受理事务内解开，不通过文件名寻找临时数据。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportSource 仅传给同事务的内部分组服务，业务行锁和登记防重由调用者落实。
type ImportSource struct {
	Sheet  perfile.Sheet     `json:"-"` // 仅供本次预检
	Ticket UploadTicket      // 原批时钟
	tx     *ent.Tx           // 锁定原上传的事务
	repo   SecretRepo        // 正式副本所用密钥簿
	plan   UploadPlan        // 受理范围
	row    *ent.HcmPerUpload // 原上传
}

// Workbook 全件就绪并通过真实结构检查才能交给授权预检或已核单人组。
func (r UploadRepo) Workbook(ctx context.Context, p UploadPlan, run func(context.Context, *ent.Tx, *ImportSource) error) error {
	if p.Category != "IMPORT" || run == nil {
		return roles.ErrInvalid
	}
	return r.Store.Jobs.withParts(ctx, p.Tenant, func(c context.Context) error { return r.workbook(c, p, run) })
}

// workbook 原批与逐人副本共用同一存储互斥，回调只使用传入事务。
func (r UploadRepo) workbook(ctx context.Context, p UploadPlan, run func(context.Context, *ent.Tx, *ImportSource) error) error {
	tx, row, err := r.locked(ctx, p)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	// 批次、报告和临时预检必须继承同一截止。
	b := &ImportSource{tx: tx, repo: r.Store, plan: p, row: row, Ticket: ticket(row)}
	defer b.release()
	if err = r.unpack(ctx, b); err != nil {
		return err
	}
	if err = run(ctx, tx, b); err != nil {
		return err
	}
	return r.commitBefore(tx, row.Deadline)
}

// unpack 复用工作簿包的格式、宏、链接、行列和解压边界检查。
func (r UploadRepo) unpack(ctx context.Context, b *ImportSource) error {
	raw, err := r.join(ctx, b.tx, b.plan)
	if err != nil {
		return err
	}
	defer clear(raw)
	sheets, err := perfile.ReadWorkbook(raw)
	if issue, ok := err.(interface{ Report() []byte }); ok {
		return rejectedWorkbook{issue}
	}
	if err != nil || len(sheets) != 1 || len(sheets[0].Rows) < 2 {
		return roles.ErrInvalid
	}
	b.Sheet = sheets[0]
	return nil
}

// release 不保留跨事务的源表和事务句柄。
func (b *ImportSource) release() {
	for _, row := range b.Sheet.Rows {
		clear(row)
	}
	*b = ImportSource{}
}

// Report 问题清单属于已锁定的上传，不能沿用单人正式副本的人员或原单。
func (b *ImportSource) Report(ctx context.Context, u SecretUse, rows []perfile.Row) (SecretRef, error) {
	return b.saveReport(ctx, u, rows, perfile.Report)
}

// saveReport 两种模板只区分报表渲染，原件用途、受理、有效期和存储登记共用同一核验。
func (b *ImportSource) saveReport(ctx context.Context, u SecretUse, rows []perfile.Row, render func([]perfile.Row) ([]byte, error)) (SecretRef, error) {
	if b == nil || b.tx == nil || b.row == nil || b.Ticket != ticket(b.row) || b.plan.Category != "IMPORT" {
		return SecretRef{}, roles.ErrInvalid
	}
	p := b.plan
	if u.Tenant != p.Tenant || u.Book != p.Book || u.Command != p.Command || u.Company == "" || u.Case < 0 || u.Person < 0 {
		return SecretRef{}, roles.ErrInvalid
	}
	body, err := render(rows)
	if err != nil {
		return SecretRef{}, roles.ErrInvalid
	}
	defer clear(body)
	// 登记键与新版预检一致，调用方已限定更早到期时也不能延长。
	use := SecretUse{Tenant: p.Tenant, Book: p.Book, Command: p.Command, Subject: p.Actor, Company: u.Company,
		Scope: reportScope(b.row.ID), Due: &b.row.Deadline}
	if u.Due != nil && u.Due.Before(b.row.Deadline) {
		use.Due = u.Due
	}
	return b.repo.Write(ctx, b.tx, SecretWrite{Use: use, Item: "REPORT", Plain: body})
}

// Adopt 单人组只复制已获准的原始行。调用方的绑定须在同一事务核对行归属并撤该组临时使用。
func (b *ImportSource) Adopt(ctx context.Context, lines []int, a Adoption) (UploadedAsset, error) {
	if b == nil || b.tx == nil || a.Bind == nil || !b.canAdopt(ctx, lines, a.Use) {
		return UploadedAsset{}, roles.ErrInvalid
	}
	body, err := b.subset(lines)
	if err != nil {
		return UploadedAsset{}, roles.ErrInvalid
	}
	defer clear(body)
	// 正式件重新密封，不引用整批或暂存对象。
	asset, err := (attachment{b.row, a.Use}).store(ctx, b.tx, b.plan, sourceBody{b.repo, body})
	if err != nil || a.Bind(ctx, b.tx, asset) != nil {
		return UploadedAsset{}, roles.ErrConflict
	}
	return asset, nil
}

// subset 只保留标题和按物理行升序核准的本组内容，编号作为文本输出。
func (b *ImportSource) subset(lines []int) ([]byte, error) {
	if len(lines) == 0 || len(lines) >= len(b.Sheet.Rows) {
		return nil, roles.ErrInvalid
	}
	rows := [][]string{b.Sheet.Rows[0]}
	last := 1
	// 重复、倒序及越界行均不能默默跳过。
	for _, n := range lines {
		if n <= last || n > len(b.Sheet.Rows) {
			return nil, roles.ErrInvalid
		}
		rows = append(rows, b.Sheet.Rows[n-1])
		last = n
	}
	return perfile.Workbook([]perfile.Sheet{{Name: b.Sheet.Name, Rows: rows}})
}

// rejectedWorkbook 保留原件拒绝类别，只向预检调用方交付受控报告。
type rejectedWorkbook struct{ issue interface{ Report() []byte } }

// Error 错误文本仍沿用通用拒绝。
func (rejectedWorkbook) Error() string { return roles.ErrInvalid.Error() }

// Unwrap 继续按原非法输入分类。
func (rejectedWorkbook) Unwrap() error { return roles.ErrInvalid }

// Report 不将原表内容带到业务回调或普通错误日志。
func (e rejectedWorkbook) Report() []byte { return e.issue.Report() }
