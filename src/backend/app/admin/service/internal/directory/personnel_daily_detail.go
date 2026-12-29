// 代表工作的银行卡号与开户行分别按资料矩阵和本次职责判断。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// detailFields 待入职不能借同人在职工作的查看资格。
func (r *dailyRead) detailFields(item *api.DailyRosterLine, w per.DailyWork) error {
	if w.Kind == "ENTRY" {
		return nil
	}
	k := dailyIdentity(w)
	a, j := r.rows[k], r.jobs[w.Segment]
	v, ok := r.versions.Resolve(a.Company, a.Org)
	if !ok || j == nil {
		return roles.ErrForbidden
	}
	// 证件号仅在当前业务日、在职工作和完整字段授权下读取。
	if a.Request.State == "ACTIVE" && r.span.From == r.basis.Today && a.detailReadable(w.Root, v.Matrix, "identity.number") {
		if err := r.detailNumber(item, j); err != nil {
			return err
		}
	}
	// 已离职或历史查询不能回退到现用卡。
	if a.Request.State != "ACTIVE" || r.span.From != r.basis.Today {
		return nil
	}
	return r.detailBank(item, j, a.bankFields(w.Root, v.Matrix))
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
