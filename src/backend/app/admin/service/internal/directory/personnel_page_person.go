// 详情敏感项只读取本工作获准的资料版本。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"

	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"time"
)

// personal 试用上界只用于提醒，资料现值只能在今日在职工作打开。
func (d pageDetail) personal() error {
	if end := d.row.Work.Fields["probationEnd"]; end != "" && d.readable("date") {
		d.item.Fields["probationEnd"] = end
	}
	if !d.isCurrent() {
		return d.retentionDates()
	}
	return d.currentDetails()
}

// currentIdentity 证件号和种类各自核权，共用同一份工作用途。
func (d pageDetail) currentIdentity() error {
	if d.readable("identity.number") {
		if err := d.detailNumber(d.item, d.job); err != nil {
			return err
		}
	}
	// 证件种类取本人的有效核准标识。
	if d.readable("identity.kind") && d.item.Fields["identity.missing"] == "" {
		kind, err := d.vault.DailyKind(d.ctx, d.Tx, d.job)
		if kind != "" {
			d.item.Fields["identity.kind"] = kind
		}
		return err
	}
	return nil
}

// retentionDates 原件清除和预计清除只按该工作独立用途返回，未授权不显示。
func (d pageDetail) retentionDates() error {
	fields := map[string]string{}
	if d.readable("identity.number") {
		fields["ID"] = "identity"
	}
	if d.readable("bank.number") {
		fields["CARD"] = "bank"
	}
	if len(fields) == 0 || d.row.Request.State != "EXIT" {
		return nil
	}
	// 历史用途只给当前工作的期限，不能从同一人在别处的工作推断。
	uses, err := d.Tx.HcmPerRetention.Query().Where(u.TenantID(d.job.TenantID), u.BookID(d.job.OriginBookID), u.EmploymentID(d.job.ID), u.CompanyKey(d.job.EmployerKey), u.ProfileIDNotNil()).Order(ent.Desc(u.FieldFromAt)).All(d.ctx)
	if err != nil {
		return err
	}
	return d.retainedFields(uses, fields)
}

// retainedFields 同一类只说明最近一份资料的状态，不从过往单据补原值。
func (d pageDetail) retainedFields(uses []*ent.HcmPerRetention, fields map[string]string) error {
	ids := make([]int64, 0, len(uses))
	for _, v := range uses {
		ids = append(ids, v.SecretID)
	}
	rows, err := d.Tx.HcmPerSecret.Query().Where(s.TenantID(d.job.TenantID), s.IDIn(ids...), s.ItemIn("ID", "CARD")).Select(s.FieldID, s.FieldItem, s.FieldPurgedAt).All(d.ctx)
	if err != nil {
		return err
	}
	index := map[int64]*ent.HcmPerSecret{}
	for _, row := range rows {
		index[row.ID] = row
	}
	d.projectRetention(uses, fields, index)
	return nil
}

// projectRetention 按业务时区回显实际清除日期和期限。
func (d pageDetail) projectRetention(uses []*ent.HcmPerRetention, fields map[string]string, index map[int64]*ent.HcmPerSecret) {
	for _, v := range uses {
		row := index[v.SecretID]
		if row == nil || fields[row.Item] == "" {
			continue
		}
		d.setDates(fields[row.Item], v.DueAt, row.PurgedAt)
		delete(fields, row.Item)
	}
}

// setDates 清除时间和计划日期分别显示。
func (d pageDetail) setDates(prefix string, due, purged *time.Time) {
	for k, t := range map[string]*time.Time{".dueOn": due, ".clearedOn": purged} {
		if t != nil {
			d.item.Fields[prefix+k] = t.In(d.access.q.At.Location()).Format(time.DateOnly)
		}
	}
}

// currentPhone 号码授权独立于证件，读取完成立即清理原始字节。
func (d pageDetail) currentPhone() error {
	if d.readable("phone") {
		q := data.DailyDocumentRead{Job: d.job, Binding: d.binding, Scope: orgDigest(d.item.Key, "phone")}
		raw, err := d.vault.DailyPhone(d.ctx, d.Tx, q)
		defer clear(raw)
		if err != nil {
			return err
		}
		if len(raw) > 0 {
			d.item.Fields["phone"] = string(raw)
		}
	}
	return nil
}
