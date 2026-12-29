// 员工详情敏感列逐个验权，照片只返回类别。
package directory

import (
	"context"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// salary 只返回业务日唯一有效的待遇。
func (d pageDetail) salary() error {
	if !d.readable("salary") {
		return nil
	}
	if d.span.From != d.basis.Today && !d.readable("history.salary") {
		return nil
	}
	row, err := d.Tx.HcmPerPay.Query().Where(p.TenantID(d.job.TenantID), p.EmploymentID(d.job.ID), p.ValidFromLTE(d.day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(d.day)), p.ReplacedByIsNil()).Only(d.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 金额通过受控资料读取并留证。
	q := data.PageSalary{DailyDocumentRead: data.DailyDocumentRead{Job: d.job, Binding: d.binding, Scope: orgDigest(d.item.Key, "salary", row.ID)}, Pay: row}
	d.item.Salary, err = d.vault.DailySalary(d.ctx, d.Tx, q)
	d.item.SalaryUnit, d.item.Currency = row.UnitKey, row.Currency
	return err
}

// note 按工作和业务日选择备注版，清空不回退。
func (d pageDetail) note() error {
	if !d.readable("note") {
		return nil
	}
	rows, err := d.Tx.HcmPerNote.Query().Where(n.TenantID(d.job.TenantID), n.EmploymentID(d.job.ID)).All(d.ctx)
	if err != nil {
		return err
	}
	return d.selectNote(rows)
}

// selectNote 业务日使用当前工作所属账套的时间。
func (d pageDetail) selectNote(rows []*ent.HcmPerNote) error {
	var versions []perstore.WorkNoteVersion
	for _, v := range rows {
		day := v.CreatedAt.In(d.access.q.At.Location()).Format(time.DateOnly)
		versions = append(versions, perstore.WorkNoteVersion{Employment: d.job.ID, Edition: v.Edition, On: day, Cleared: v.Cleared, Unavailable: true})
	}
	// 按实际业务日定位版本，空版不解封。
	chosen, err := perstore.NoteAt(versions, d.job.ID, d.span.From)
	if err != nil {
		return err
	}
	// 本版备注没有本工作用途时，不交付内容或可写版本。留痕失败仍然回滚。
	if chosen.Edition > 0 && !chosen.Cleared {
		err = d.noteText(chosen.Edition)
		if errors.Is(err, roles.ErrForbidden) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	d.item.NoteVersion = fmt.Sprint(chosen.Edition)
	return nil
}

// noteText 原文沿用名册的资料仓储和审计。
func (d pageDetail) noteText(edition int64) error {
	store := d.vault
	store.Authorize = func(_ context.Context, tx *ent.Tx, q data.SecretRead) (string, error) {
		if tx != d.Tx || q.Binding != d.binding || !d.readable("note") {
			return "", roles.ErrForbidden
		}
		return orgDigest(d.item.Key, d.job.ID, edition), nil
	}
	q := data.NoteRead{Employment: d.job.ID, Binding: d.binding, Edition: edition}
	raw, err := data.ReadRosterNote(d.ctx, d.Tx, data.WorkNotes{Store: store}, q)
	defer clear(raw)
	if err == nil {
		d.item.Note = string(raw)
	}
	return err
}
