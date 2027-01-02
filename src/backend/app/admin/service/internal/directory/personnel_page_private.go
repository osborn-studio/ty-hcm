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

// salaryAllowed 看今天的工资要工资权限，看以前的日期还要「历史工资」权限。
func (d pageDetail) salaryAllowed() bool {
	return d.readable("salary") && (d.span.From == d.basis.Today || d.readable("history.salary"))
}

// salary 有权且有待遇时只标示遮住，给出计薪单位和币种，不给任何数字。
func (d pageDetail) salary() error {
	if !d.salaryAllowed() {
		return nil
	}
	q, err := d.payRead()
	if err != nil || q == nil {
		return err
	}
	if err = d.vault.SalaryKept(d.ctx, d.Tx, *q); err != nil {
		return err
	}
	// 遮住项不带任何数字，只表示有内容可以查看。
	maskItem(d.item, "salary", "")
	d.item.SalaryUnit, d.item.Currency = q.Pay.UnitKey, q.Pay.Currency
	return nil
}

// payRead 定位业务日唯一有效的待遇和本次查看范围，没有待遇时返回空。
func (d pageDetail) payRead() (*data.PageSalary, error) {
	row, err := d.Tx.HcmPerPay.Query().Where(p.TenantID(d.job.TenantID), p.EmploymentID(d.job.ID), p.ValidFromLTE(d.day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(d.day)), p.ReplacedByIsNil()).Only(d.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 范围绑定本次名册行和这份待遇，查看记录据此核对。
	read := data.DailyDocumentRead{Job: d.job, Binding: d.binding, Scope: orgDigest(d.item.Key, "salary", row.ID)}
	return &data.PageSalary{DailyDocumentRead: read, Pay: row}, nil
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
