// 代表工作的银行卡号与开户行分别按资料矩阵和本次职责判断。
package directory

import (
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// currentDetails 在职工作已核权，单项用途未登记或被拒时不返回该项，也不标示缺件。
func (d pageDetail) currentDetails() error {
	// 不借用其他工作的资料，密文损坏、查阅留痕失败等错误仍须回滚。
	for _, read := range []func() error{d.currentIdentity, d.currentBank, d.currentPhone} {
		if err := read(); err != nil && !errors.Is(err, roles.ErrForbidden) {
			return err
		}
	}
	return nil
}

// currentBank 按本工作获权的卡片字段查阅工资卡。
func (d pageDetail) currentBank() error {
	return d.detailBank(d.item, d.job, d.row.bankFields(d.row.Work.Root, d.matrix))
}

// detailBank 只有获准的卡字段才读取同一工作的整卡。
func (r *dailyRead) detailBank(item *api.DailyRosterLine, j *ent.HcmPerEmployment, keys []string) error {
	// 没有相关查看资格时不读取密文。
	if len(keys) == 0 {
		return nil
	}
	card, err := r.vault.DailyMask(r.ctx, r.Tx, j, "CARD")
	if err != nil {
		return err
	}
	showDailyCard(item, keys, card)
	return nil
}

// showDailyCard 开户行和持卡人照旧显示，卡号只列出遮住后的样子。未登记时标示待补。
func showDailyCard(item *api.DailyRosterLine, keys []string, card data.DailyMask) {
	values := map[string]string{"bank.name": card.Bank}
	// 已核工资卡持卡人为员工本人。
	if card.Found {
		values["bank.holder"] = item.Fields["name"]
	} else {
		item.Fields["bank.missing"] = "true"
	}
	for _, k := range keys {
		if k != "bank.number" {
			item.Fields[k] = values[k]
		} else if card.Found {
			maskItem(item, k, card.Tail)
		}
	}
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

// detailNumber 本工作可用的现行证件号只列出遮住后的样子，完整号码由「查看」另取。
func (r *dailyRead) detailNumber(item *api.DailyRosterLine, j *ent.HcmPerEmployment) error {
	mask, err := r.vault.DailyMask(r.ctx, r.Tx, j, "ID")
	if err != nil {
		return err
	}
	if mask.Found {
		maskItem(item, "identity.number", mask.Tail)
	} else {
		item.Fields["identity.missing"] = "true"
	}
	return nil
}
