// 代表工作的银行卡号与开户行分别按资料矩阵和本次职责判断。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	doc "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// unregisteredWork 旧版跨公司调入或重新入职可能整份工作从未登记资料用途。
func (d pageDetail) unregisteredWork() (bool, error) {
	j := d.job
	// 曾经登记过的工作仍走逐项核验，不能把撤权、过期或损坏当成旧版漏登。
	found, err := d.Tx.HcmPerRetention.Query().Where(use.TenantID(j.TenantID), use.EmploymentID(j.ID), use.ProfileIDNotNil()).Exist(d.ctx)
	if err != nil || found {
		return false, err
	}
	// 只核实同人、同次修订、同日交割，不读取原公司的资料或用途。
	ref := fmt.Sprintf("PER-TRANSFER-%d", j.RevisionID)
	prior := d.Tx.HcmPerEmployment.Query().Where(job.TenantID(j.TenantID), job.PersonID(j.PersonID), job.IDNEQ(j.ID))
	moved, err := prior.Clone().Where(job.EmployerKeyNEQ(j.EmployerKey), job.ValidUntil(j.ValidFrom), job.ExitRef(ref)).Exist(d.ctx)
	if err != nil || moved {
		return moved, err
	}
	// 重新入职须同时有已结束的原工作和已生效的本人新入职单。
	ended, err := prior.Where(job.ValidUntilLTE(j.ValidFrom), job.ExitRefNotNil()).Exist(d.ctx)
	if err != nil || !ended {
		return false, err
	}
	return d.Tx.HcmPerDocket.Query().Where(doc.TenantID(j.TenantID), doc.BookID(j.OriginBookID), doc.CompanyKey(j.EmployerKey),
		doc.PersonID(j.PersonID), doc.RevisionID(j.RevisionID), doc.Kind("ENTRY"), doc.Stage("APPLIED")).Exist(d.ctx)
}

// currentDetails 已确认当日在职后，逐项按选中的工作核验资料。
func (d pageDetail) currentDetails() error {
	// 无本工作用途时不借用原工作资料，也不把未获授权显示为缺件。
	gap, err := d.unregisteredWork()
	if err != nil || gap {
		return err
	}
	if d.readable("identity.number") {
		if err := d.detailNumber(d.item, d.job); err != nil {
			return err
		}
	}
	// 只查本工作已获权的卡片字段。
	if err := d.detailBank(d.item, d.job, d.row.bankFields(d.row.Work.Root, d.matrix)); err != nil {
		return err
	}
	return d.currentContact()
}

// detailBank 只有获准的卡字段才读取同一工作的整卡。
func (r *dailyRead) detailBank(item *api.DailyRosterLine, j *ent.HcmPerEmployment, keys []string) error {
	// 没有相关查看资格时不读取密文。
	if len(keys) == 0 {
		return nil
	}
	raw, err := r.vault.DailyCard(r.ctx, r.Tx, j)
	defer clear(raw)
	if err != nil {
		return err
	}
	return showDailyCard(item, keys, raw)
}

// showDailyCard 已获权但未登记时保留空值，受损的密文不能伪装成空值。
func showDailyCard(item *api.DailyRosterLine, keys []string, raw []byte) error {
	var card struct {
		Name   string `json:"name"`
		Number string `json:"number"`
	}
	if len(raw) > 0 && (json.Unmarshal(raw, &card) != nil || card.Name == "" || card.Number == "") {
		return roles.ErrConflict
	}
	values := map[string]string{"bank.name": card.Name, "bank.number": card.Number}
	// 已核工资卡持卡人为员工本人。
	if len(raw) > 0 {
		values["bank.holder"] = item.Fields["name"]
	} else {
		item.Fields["bank.missing"] = "true"
	}
	for _, k := range keys {
		item.Fields[k] = values[k]
	}
	return nil
}

// bankFields 每一列均须由本工作同一份完整授权放行。
func (a DailyAssignment) bankFields(root string, m per.FieldMatrix) []string {
	var keys []string
	for _, key := range []string{"bank.name", "bank.number", "bank.holder"} {
		if a.detailReadable(root, m, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// detailReadable 按选中工作和字段逐项核对目录授权与资料矩阵。
func (a DailyAssignment) detailReadable(root string, m per.FieldMatrix, key string) bool {
	q := a.Request
	use := "read"
	if key == "identity.photo" || key == "bank.photo" {
		use = "original"
	}
	q.Fields = map[string]string{key: use}
	return (per.FieldAccess{Subject: root}).AllowsVersion(q, a.Grants, m)
}

// detailNumber 回读本工作可用的现行证件号，详情事务提交前须先成功登记查阅。
func (r *dailyRead) detailNumber(item *api.DailyRosterLine, j *ent.HcmPerEmployment) error {
	q := data.DailyDocumentRead{Job: j, Binding: r.binding, Scope: orgDigest(r.basis.Scope, r.basis.Epoch, item.Key, "identity.number")}
	raw, err := r.vault.DailyDocument(r.ctx, r.Tx, q)
	defer clear(raw)
	if err != nil {
		return err
	}
	if len(raw) > 0 {
		item.Fields["identity.number"] = string(raw)
	} else {
		item.Fields["identity.missing"] = "true"
	}
	return nil
}
