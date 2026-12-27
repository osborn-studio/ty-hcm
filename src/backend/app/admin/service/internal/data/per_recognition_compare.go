// 只在采纳结果时按需打开已授权字段，录入原值不会传送给图像识别进程。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// comparisonUse 在核验照片和比对原值时按主键顺序一次锁住两件，再批量核用途。
func (t *recognitionTx) comparisonUse(ctx context.Context) (*ent.HcmPerRetention, error) {
	original, value := t.Asset.Ref.Freeze(), t.Input.Value
	if original.Tenant != value.Tenant || value.ID == original.ID || value.ID <= 0 {
		return nil, errSecret
	}
	scope, err := t.comparisonSecrets(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := t.HcmPerSecret.Query().Where(s.TenantID(t.Job.Tenant), s.IDIn(original.ID, value.ID), scope, s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil || len(rows) != 2 {
		return nil, errSecret
	}
	// 取锁按主键顺序，处理按照片在前、原值在后。
	if rows[0].ID != original.ID {
		rows[0], rows[1] = rows[1], rows[0]
	}
	if reference(rows[0]) != t.Asset.Ref || reference(rows[1]).Freeze() != value {
		return nil, errSecret
	}
	// 比对不对外返回录入值，只在本次采纳事务内解密。
	return t.compareWith(ctx, rows[1])
}

// compareWith 原值与照片同属本修订、同一人及公司，两个期限均覆盖提交。
func (t *recognitionTx) compareWith(ctx context.Context, row *ent.HcmPerSecret) (*ent.HcmPerRetention, error) {
	uses, err := t.store.Uses.readable(ctx, t.Tx, []SecretLink{t.Asset.Ref.Freeze(), t.Input.Value})
	if err != nil {
		return nil, errSecret
	}
	q := t.request()
	photo := comparisonShare(q, uses)
	q.Ref, q.Scope = reference(row), t.Input.Scope
	value := comparisonShare(q, uses)
	if !t.belongs(photo) || !t.belongs(value) {
		return nil, errSecret
	}
	targetGuard(t.Tx, photo)
	targetGuard(t.Tx, value)
	return photo, t.openValue(row)
}

// comparisonShare 不同原件可复用同一业务用途，仍须精确核对密文行。
func comparisonShare(q SecretRead, uses []*ent.HcmPerRetention) *ent.HcmPerRetention {
	var selected []*ent.HcmPerRetention
	for _, u := range uses {
		if u.SecretID == q.Ref.ID {
			selected = append(selected, u)
		}
	}
	return soleReadUse(q, selected)
}

// openValue 整卡为单一密文，按当前项抽取允许的值。
func (t *recognitionTx) openValue(row *ent.HcmPerSecret) error {
	raw, err := t.store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return errSecret
	}
	t.Target.Value = t.selectedValue(raw)
	if t.Target.Value == "" {
		return errSecret
	}
	return nil
}

// belongs 不能用另一修订的同名资料替换已登记值。
func (t *recognitionTx) belongs(u *ent.HcmPerRetention) bool {
	return u != nil && usable(u) && u.SubjectKey != nil && *u.SubjectKey == t.Use.Subject && u.CaseID != nil && *u.CaseID == t.Use.Case &&
		u.CompanyKey != nil && *u.CompanyKey == t.Use.Company
}

// selectedValue 不将卡上自报姓名用作员工姓名。
func (t *recognitionTx) selectedValue(raw []byte) string {
	if t.Input.Value.Item != "CARD" {
		return string(raw)
	}
	var card struct {
		Name   string `json:"name"`   // 开户行。
		Number string `json:"number"` // 卡号。
	}
	if json.Unmarshal(raw, &card) != nil {
		return ""
	}
	if t.Job.Field == per.CardBank {
		return card.Name
	}
	return card.Number
}
