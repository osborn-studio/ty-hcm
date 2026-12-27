// 调薪只引用有效的核算组合和独立密封金额。明文只在本次获权请求中存在。
package perstore

import (
	"context"
	"crypto/rand"

	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SalaryPolicy 按原政策键择期，核对核算主账、组织及批准的组合。
func (q Lookup) SalaryPolicy(ctx context.Context, db *ent.Client, p *ent.HcmPerPay) ([2]string, error) {
	source, err := db.HcmPerPolicy.Get(ctx, p.PolicyID)
	if err != nil {
		return [2]string{}, err
	}
	if source.TenantID != q.Tenant || source.Kind != "APPROVAL" {
		return [2]string{}, roles.ErrConflict
	}
	row, err := q.PolicyAt(ctx, db, PolicyRead{Kind: source.Kind, Key: source.PolicyKey})
	if err != nil {
		return [2]string{}, err
	}
	// 已切换政策的工资组需先核清原待遇，不能按同名组合推断。
	spec, err := parseApproval(row.Spec)
	if err != nil || row.ID != source.ID || spec.pay == nil || spec.Company == "" || spec.pay.Group != p.PayGroup || spec.pay.Currency != p.Currency || spec.pay.Unit != p.UnitKey {
		return [2]string{}, roles.ErrConflict
	}
	return [2]string{spec.Company, spec.pay.Payor}, nil
}

// SealSalary 授权和精度核验后密封本人的新金额，原单失败则密文也回滚。
func SealSalary(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, amount string) (int64, error) {
	v, _ := ctx.Value(personnelVaultKey{}).(*per.Envelope)
	if v == nil {
		return 0, ErrVaultUnavailable
	}
	if !per.ValidSalaryAmount(amount) {
		return 0, roles.ErrInvalid
	}
	// 轮换后不能再使用旧版设施写入。
	ref := per.SecretRef{Tenant: job.TenantID, UID: rand.Text(), Item: "SALARY", Version: v.Version()}
	newer, err := tx.HcmPerSecret.Query().Where(k.TenantID(ref.Tenant), k.Item(ref.Item), k.KeyVersionGT(ref.Version)).Exist(ctx)
	if err != nil {
		return 0, err
	}
	if newer {
		return 0, roles.ErrConflict
	}
	// 密文必须与所属企业、用途和资料号同时匹配。
	raw, err := v.Seal(ref, []byte(amount))
	if err != nil {
		return 0, err
	}
	return saveSalary(ctx, tx, job, &ent.HcmPerSecret{UID: ref.UID, Cipher: &raw, KeyVersion: ref.Version, Item: ref.Item})
}

// saveSalary 只接受已密封资料，保存后返回本人的受控编号。
func saveSalary(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, secret *ent.HcmPerSecret) (int64, error) {
	raw := *secret.Cipher
	r, err := tx.HcmPerSecret.Create().SetTenantID(job.TenantID).SetUID(secret.UID).SetItem(secret.Item).SetPersonID(job.PersonID).
		SetCipher(raw).SetDigest(digest(raw)).SetKeyVersion(secret.KeyVersion).Save(ctx)
	if err != nil {
		return 0, err
	}
	return r.ID, nil
}

// SalaryPair 核验两份原始密文，停用、清除、串人和篡改均不能沿用。
type SalaryPair struct {
	Before, After int64  // 旧金额与拟生效金额资料号
	Proof         string // 两份密文及其版本的指纹
}

// Amounts 批量读取，只在对照接口返回明文，业务办理仅核对后丢弃。
func (p *SalaryPair) Amounts(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment) (string, string, error) {
	v, _ := ctx.Value(personnelVaultKey{}).(*per.Envelope)
	if v == nil {
		return "", "", ErrVaultUnavailable
	}
	rows, err := tx.HcmPerSecret.Query().Where(k.TenantID(job.TenantID), k.PersonID(job.PersonID), k.Item("SALARY"), k.PurgedAtIsNil(),
		k.IDIn(p.Before, p.After)).Order(ent.Asc(k.FieldID)).ForShare().All(ctx)
	if err != nil {
		return "", "", err
	}
	if len(rows) != 2 {
		return "", "", roles.ErrConflict
	}
	return p.values(v, rows)
}

// values 两个引用均可读取才产生用于冻结的证明。
func (p *SalaryPair) values(v *per.Envelope, rows []*ent.HcmPerSecret) (string, string, error) {
	// 引用按业务方向取，不能假定最晚创建者就是新值。
	values := map[int64]string{}
	for _, r := range rows {
		value, err := salaryValue(v, r)
		if err != nil {
			return "", "", err
		}
		values[r.ID] = value
	}
	p.Proof = digest([]byte(rows[0].Digest + rows[1].Digest))
	return values[p.Before], values[p.After], nil
}

// salaryValue 无法按原密钥版本解封时不接受该依据。
func salaryValue(v *per.Envelope, r *ent.HcmPerSecret) (string, error) {
	if r.Cipher == nil || r.Digest != digest(*r.Cipher) {
		return "", roles.ErrConflict
	}
	ref := per.SecretRef{Tenant: r.TenantID, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	raw, err := v.Open(ref, *r.Cipher)
	if err != nil {
		return "", ErrVaultUnavailable
	}
	if !per.ValidSalaryAmount(string(raw)) {
		return "", roles.ErrConflict
	}
	return string(raw), nil
}
