// 新版原件只在 0020 的加锁回调内交给预检和逐组确认，不保留明文工作表。
package directory

import (
	"context"
	"encoding/hex"
	"maps"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportIntake 由当前选账、已授权的接收门店和已登记的上传命令生成。
type ImportIntake struct {
	Upload data.UploadPlan      // 已验签的全件与身份
	Lookup perstore.Lookup      // 业务日期和签认模板键
	Layout perfile.ImportLayout // 原模板用途
	Scope  string               // 当前授权范围摘要
}

// ImportEvidence 按原件逐行提取的真实身份、前件、授权和核验结论。
type ImportEvidence struct {
	Index   ImportIndex                               // 业务来源和核验结论
	Permits map[int]ImportPermit                      // 同一时点的整行授权
	Guide   func([]perfile.Row, map[int]ImportReview) // 整行核权之后才可生成本人指引
}

// ImportInspection 在锁内一次查齐本次原件行的归属、规则和当前权限。
type ImportInspection func([]perfile.Row) (ImportEvidence, error)

// basis 模板换版、跨账或上传摘要缺失一律重新核对，不能拿当前时间重建首传。
func (q ImportIntake) basis(t data.UploadTicket, ref perstore.ImportTemplateRef) (ImportPreflight, error) {
	p := q.Upload
	if p.Tenant != q.Lookup.Tenant || p.Book != q.Lookup.Book || p.Edition != ref.ID || ref.ID < 1 || ref.Company == "" || ref.Revision == "" || q.Scope == "" {
		return ImportPreflight{}, roles.ErrConflict
	}
	if t.ID < 1 || t.Root < 1 || t.First.IsZero() || p.Category != "IMPORT" {
		return ImportPreflight{}, roles.ErrInvalid
	}
	raw, err := hex.DecodeString(p.Digest)
	if err != nil || len(raw) != 32 {
		return ImportPreflight{}, roles.ErrInvalid
	}
	// 同样内容重新上传，也不能复用其他绑定或旧尝试下已选的组。
	scope := orgDigest(q.Scope, p.Member, p.Binding, p.Actor, p.Principal, p.Target, p.Command, t.Root, t.ID, ref.ID)
	return ImportPreflight{First: t.First, Layout: q.Layout, Digest: [32]byte(raw), Scope: scope, Revision: ref.Revision}, nil
}

// owns 不允许从另一上传者处借用业务行资格，实际业务账套可以不同。
func (q ImportIntake) owns(e ImportEvidence) bool {
	p := q.Upload
	if e.Index.Tenant != p.Tenant || e.Index.Receive != p.Book || p.Actor == "" || p.Member <= 0 || p.Binding <= 0 {
		return false
	}
	for _, v := range e.Permits {
		if v.Request.Actor != p.Actor || v.Request.Member != p.Member || v.Request.Tenant != p.Tenant {
			return false
		}
	}
	return true
}

// reviewRows 已知身份仍须通过本次矩阵，缺项不得以旧的 Checked 放行。
func (p ImportPreflight) reviewRows(ctx context.Context, db *ent.Client, rows []perfile.Row, e ImportEvidence) (ImportPlan, error) {
	x, cols, err := e.Index.restrictRows(ctx, db, ImportAuthority{Layout: p.Layout, Rows: e.Permits})
	if err != nil {
		return ImportPlan{}, err
	}
	// 本人核验只读授权结论和原行副本，不得将未授权行的去向写入清单。
	if p.Layout == perfile.HireLayout && e.Guide != nil {
		copyRows := perfile.CloneRows(rows)
		e.Guide(copyRows, maps.Clone(x.Reviews))
		p.hireGuidance(rows, copyRows)
	}
	checked, err := p.checked(rows, x.Reviews, cols)
	if err != nil {
		return ImportPlan{}, err
	}
	return x.plan(p, checked)
}

// ImportSession 在原件回调中重查同一模板、同一批和逐行资料权。
type ImportSession struct {
	Intake ImportIntake       // 原授权范围和验签声明
	Source *data.ImportSource // 仅本事务可用
	Tx     *ent.Tx            // 持有原批锁
}

// template 只在持有原件的事务内解析当前核准版本及公司。
func (s ImportSession) template(ctx context.Context, inspect ImportInspection) (ImportPreflight, string, error) {
	q := s.Intake
	if inspect == nil || s.Tx == nil || s.Source == nil {
		return ImportPreflight{}, "", roles.ErrForbidden
	}
	ref, err := perstore.LoadImportTemplate(ctx, s.Tx.Client(), q.Lookup, q.Layout)
	if err != nil {
		return ImportPreflight{}, "", err
	}
	p, err := q.basis(s.Source.Ticket, ref)
	return p, ref.Company, err
}

// Check 初次预检及选组都重读原件，只有首次预检登记报告，错误由调用方整笔回滚。
func (s ImportSession) Check(ctx context.Context, inspect ImportInspection, report bool) (ImportPlan, data.SecretRef, error) {
	p, company, err := s.template(ctx, inspect)
	if err != nil {
		return ImportPlan{}, data.SecretRef{}, err
	}
	// 由受控原件返回物理位置，核验方只拿独立副本。
	rows, err := s.Source.OriginalRows(s.Tx, s.Intake.Upload, p.Layout)
	if err != nil {
		return ImportPlan{}, data.SecretRef{}, err
	}
	plan, err := s.review(ctx, p, rows, inspect)
	if err != nil || !report {
		return plan, data.SecretRef{}, err
	}
	saved, err := s.Source.SaveIssues(ctx, company, rows)
	if err != nil {
		return ImportPlan{}, data.SecretRef{}, err
	}
	return plan, saved, nil
}

// review 原文件值和原始问题不可被核验者改写，仅接受约定的新人指引。
func (s ImportSession) review(ctx context.Context, p ImportPreflight, rows []perfile.Row, inspect ImportInspection) (ImportPlan, error) {
	copyRows := perfile.CloneRows(rows)
	e, err := inspect(copyRows)
	if err != nil {
		return ImportPlan{}, err
	}
	if !s.Intake.owns(e) || p.Layout == perfile.HireLayout && e.Guide == nil {
		return ImportPlan{}, roles.ErrForbidden
	}
	return p.reviewRows(ctx, s.Tx.Client(), rows, e)
}
