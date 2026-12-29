// 启用核对页只解开本页人组的原件，用途、版本和保留期整批核验。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// OpeningRead 保留原核对的命令归属，原文仅在本次事务使用。
type OpeningRead struct {
	Use  SecretUse     // 原经办及公司
	Ref  SecretRef     // 受控原件
	Rows []perfile.Row // 通过保留期和核准模板检查的原始值
}

// OpeningPages 固定次数加载密文和用途，任何一项失败则拒绝整页。
func (r SecretRepo) OpeningPages(ctx context.Context, tx *ent.Tx, reads []*OpeningRead) error {
	if len(reads) == 0 {
		return nil
	}
	var ids []int64
	for _, v := range reads {
		ids = append(ids, v.Ref.ID)
	}
	return r.openingBatch(ctx, tx, reads, ids)
}

// openingBatch 只读仍然有效的启用暂存件，不读取其他类型。
func (r SecretRepo) openingBatch(ctx context.Context, tx *ent.Tx, reads []*OpeningRead, ids []int64) error {
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(reads[0].Use.Tenant), s.IDIn(ids...), s.Item("TEMP"), s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForShare().All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) || r.Keys == nil {
		return errSecret
	}
	batch, err := r.pageUses(ctx, tx, rows)
	if err != nil {
		return err
	}
	// 只从原单的唯一用途解封，不回传整份文件。
	for _, v := range reads {
		if err = v.readOpening(tx, r, batch[v.Ref.ID]); err != nil {
			return err
		}
	}
	return nil
}

// readOpening 与正式核对一样检查原命令和原单，事务提交时再验保留期。
func (v *OpeningRead) readOpening(tx *ent.Tx, r SecretRepo, b unsealBatch) error {
	f, u := v.Ref, v.Use
	row := b.byID[f.ID]
	use := soleReadUse(SecretRead{Ref: f, Book: u.Book, Scope: u.Scope}, b.uses)
	if row == nil || row.UID != f.UID || row.TenantID != f.Tenant || f.Item != "TEMP" || !viewID(row.CommandID, u.Command) || !viewID(row.CaseID, u.Case) {
		return errSecret
	}
	if use == nil || !usable(use) || !u.sameOpening(use) {
		return errSecret
	}
	// 交付前再核验截止。
	targetGuard(tx, use)
	// 整份明文从不返回给调用方或写回数据库。
	raw, err := r.Keys.verify(row)
	if err != nil {
		return errSecret
	}
	defer clear(raw)
	v.Rows, err = perfile.OpeningLayout.Check(raw)
	if err != nil {
		return errSecret
	}
	return nil
}
