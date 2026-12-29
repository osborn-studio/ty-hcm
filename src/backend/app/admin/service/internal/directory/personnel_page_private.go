// 员工详情敏感列逐个验权，照片只返回类别。
package directory

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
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

// photos 仅列本工作仍可用的证卡原件类别，读取时必须再次查验。
func (d pageDetail) photos() error {
	var categories []string
	if d.readable("identity.photo") {
		categories = append(categories, "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO")
	}
	if d.row.Request.Action == "handle" && d.readable("bank.photo") {
		categories = append(categories, "BANK_CARD")
	}
	if len(categories) == 0 {
		return nil
	}
	// 只给仍在用途内的照片入口。
	ids, err := d.photoSecrets()
	if err != nil || len(ids) == 0 {
		return err
	}
	d.item.Photos, err = d.Tx.HcmPerAsset.Query().Where(a.TenantID(d.job.TenantID), a.SecretIDIn(ids...), a.CategoryIn(categories...), a.SupersededAtIsNil(), a.FirstAtLT(d.day.AddDate(0, 0, 1))).
		Order(ent.Asc(a.FieldCategory)).Select(a.FieldCategory).Strings(d.ctx)
	return err
}

// photoSecrets 不以人员相同替代同一份工作的用途。
func (d pageDetail) photoSecrets() ([]int64, error) {
	var uses []int64
	err := d.Tx.HcmPerRetention.Query().Where(u.TenantID(d.job.TenantID), u.BookID(d.job.OriginBookID), u.CompanyKey(d.job.EmployerKey), u.EmploymentID(d.job.ID), u.State("OPEN"), u.ClosedAtIsNil(),
		u.FromAtLTE(d.Now), u.Or(u.UseUntilIsNil(), u.UseUntilGT(d.Now)), u.Or(u.DueAtIsNil(), u.DueAtGT(d.Now))).Select(u.FieldSecretID).Scan(d.ctx, &uses)
	if err != nil || len(uses) == 0 {
		return nil, err
	}
	return d.Tx.HcmPerSecret.Query().Where(s.TenantID(d.job.TenantID), s.IDIn(uses...), s.PurgedAtIsNil(), s.EraseState("OPEN")).IDs(d.ctx)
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
	d.item.NoteVersion = fmt.Sprint(chosen.Edition)
	if chosen.Edition > 0 && !chosen.Cleared {
		return d.noteText(chosen.Edition)
	}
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
