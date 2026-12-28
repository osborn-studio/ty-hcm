// 代表工作的银行卡号与开户行分别按资料矩阵和本次职责判断。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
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
	keys := a.bankFields(w.Root, v.Matrix)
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
	for _, k := range keys {
		item.Fields[k] = values[k]
	}
	return nil
}

// bankFields 每一列均须由本工作同一份完整授权放行。
func (a DailyAssignment) bankFields(root string, m per.FieldMatrix) []string {
	var keys []string
	for _, key := range []string{"bank.name", "bank.number"} {
		q := a.Request
		q.Fields = map[string]string{key: "read"}
		if (per.FieldAccess{Subject: root}).AllowsVersion(q, a.Grants, m) {
			keys = append(keys, key)
		}
	}
	return keys
}
