// 原批只交给服务端的身份、资料权和发单流程。客户端不得回传预检明文。
package service

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// HireWorkbook 从锁定的登记、前件和当前权限一次读齐本批核实结果。
type HireWorkbook struct {
	display bool                                                                                             // 预检页面需要目录名称
	Repo    data.UploadRepo                                                                                  // 已配置当前经办的验签仓库
	Intake  directory.ImportIntake                                                                           // 预检和选组共用同一原批
	Inspect func(context.Context, *ent.Tx, []perfile.Row) (HireIndex, map[int]directory.ImportPermit, error) // 同事务内按登记查证
}

// HireSummary 只公布本批位置、选择快照和受控问题清单引用。
type HireSummary struct {
	Snapshot string         // 本次预检摘要
	Notices  []HireNotice   // 可公开的逐行指引
	Report   data.SecretRef // 仍按首传计期
}

// Preview 仅在密封清单和原件事务成功后交付快照。
func (b HireWorkbook) Preview(ctx context.Context) (HireSummary, error) {
	p, ref, err := b.review(ctx, true)
	if err != nil {
		return HireSummary{}, err
	}
	return HireSummary{Snapshot: p.Snapshot(), Notices: p.Notices(), Report: ref}, nil
}

// Confirm 从已验签原件重取当前预检，释放整批锁后逐人取同一登记的开户和业务锁。
func (b HireWorkbook) Confirm(ctx context.Context, sel directory.ImportSelection, filing HireFiling) ([]HireResult, error) {
	if filing.Check == nil || filing.Resolve == nil || filing.Use == nil || b.Repo.Store.DB == nil {
		return nil, roles.ErrForbidden
	}
	p, _, err := b.review(ctx, false)
	if err != nil {
		return nil, err
	}
	port := LockedHires{Actor: b.Repo.Store.Session, Store: roles.New(b.Repo.Store.DB), Check: filing.Check, Resolve: filing.Resolve, original: &hireOriginal{book: b, use: filing.Use}}
	return p.Confirm(ctx, time.Now().UTC(), sel, port)
}

// review 身份检查和授权矩阵使用相同事务，核验器无权替换原件值。
func (b HireWorkbook) review(ctx context.Context, report bool) (HirePreview, data.SecretRef, error) {
	if b.Inspect == nil || b.Intake.Layout != perfile.HireLayout {
		return HirePreview{}, data.SecretRef{}, roles.ErrForbidden
	}
	var p HirePreview
	var ref data.SecretRef
	err := b.Repo.Workbook(ctx, b.Intake.Upload, func(c context.Context, tx *ent.Tx, src *data.ImportSource) error {
		p.first, p.deadline = src.Ticket.First, src.Ticket.Deadline
		s := directory.ImportSession{Intake: b.Intake, Tx: tx, Source: src}
		// 只有通过完整核权的行才提供返聘或指回原登记的提示。
		var e error
		p.plan, ref, e = s.Check(c, b.inspection(c, tx, &p), report)
		if e != nil || !b.display {
			return e
		}
		return p.intakeNames(c, tx, b.Intake.Lookup)
	})
	if err != nil {
		return HirePreview{}, data.SecretRef{}, err
	}
	return p, ref, nil
}

// inspection 仅允许原授权检查提供行资料。
func (b HireWorkbook) inspection(c context.Context, tx *ent.Tx, p *HirePreview) directory.ImportInspection {
	return func(rows []perfile.Row) (directory.ImportEvidence, error) {
		x, grants, err := b.Inspect(c, tx, rows)
		return directory.ImportEvidence{Index: x.Index, Permits: grants, Guide: p.workbookGuide(x)}, err
	}
}

// workbookGuide 覆盖初检的许可结论，复用单人登记、同名同安排和账号相似核查。
func (p *HirePreview) workbookGuide(x HireIndex) func([]perfile.Row, map[int]directory.ImportReview) {
	return func(rows []perfile.Row, reviews map[int]directory.ImportReview) {
		x.Index.Reviews = reviews
		p.lines = x.check(rows)
	}
}
