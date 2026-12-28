// 调薪只引用有效的核算组合和独立密封金额。明文只在本次获权请求中存在。
package perstore

import (
	"context"
	"crypto/rand"
	"strings"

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
	if !per.ValidSalaryAmount(amount) {
		return 0, roles.ErrInvalid
	}
	return sealMoveText(ctx, tx, job, moveText{item: "SALARY", value: amount})
}

// moveText 封存前已按各自用途验证的本次输入。
type moveText struct {
	item  string // 资料用途
	value string // 仅在当前请求中使用
}

// SealExemptReason 免占原因独立绑定员工与用途，同次创建失败一并回滚。
func SealExemptReason(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, reason string) (int64, error) {
	if strings.TrimSpace(reason) == "" {
		return 0, roles.ErrConflict
	}
	return sealMoveText(ctx, tx, job, moveText{item: "EXEMPT_REASON", value: reason})
}

// sealMoveText 工资与免占原因按各自用途写入，不能相互替代。
func sealMoveText(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, value moveText) (int64, error) {
	facility := Vault(ctx)
	if facility == nil {
		return 0, ErrVaultUnavailable
	}

	// 轮换后不能再使用旧版设施写入。
	v, err := facility.Writer(ctx, tx, job.TenantID, value.item)
	if err != nil || v == nil {
		return 0, ErrVaultUnavailable
	}
	ref := per.SecretRef{Tenant: job.TenantID, UID: rand.Text(), Item: value.item, Version: v.Version()}
	// 密文必须与所属企业、用途和资料号同时匹配。
	raw, err := v.Seal(ref, []byte(value.value))
	if err != nil {
		return 0, err
	}
	return saveMoveText(ctx, tx, job, &ent.HcmPerSecret{UID: ref.UID, Cipher: &raw, KeyVersion: ref.Version, Item: ref.Item})
}

// saveMoveText 只接受已密封资料，保存后返回本人的受控编号。
func saveMoveText(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, secret *ent.HcmPerSecret) (int64, error) {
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
	v := Vault(ctx)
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
func (p *SalaryPair) values(v EnterpriseVault, rows []*ent.HcmPerSecret) (string, string, error) {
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
func salaryValue(facility EnterpriseVault, r *ent.HcmPerSecret) (string, error) {
	if r.Cipher == nil || r.Digest != digest(*r.Cipher) {
		return "", roles.ErrConflict
	}
	ref := per.SecretRef{Tenant: r.TenantID, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	v := facility.Reader(ref.Tenant, ref.Item, ref.Version)
	if v == nil || ref.Version <= 0 {
		return "", ErrVaultUnavailable
	}
	raw, err := v.Open(ref, *r.Cipher)
	if err != nil {
		return "", ErrVaultUnavailable
	}
	// 仅允许符合工资精度的实际金额，解封后清理临时缓冲。
	defer clear(raw)
	if !per.ValidSalaryAmount(string(raw)) {
		return "", roles.ErrConflict
	}
	return string(raw), nil
}

// TransferPayroll 只把目标组织核准的工资单位和真实行号交给调动原件。
func (q Lookup) TransferPayroll(ctx context.Context, db *ent.Client, target *TransferTarget, key string) (*ent.HcmPerPay, error) {
	q.Store = target.Store
	row, err := q.PolicyAt(ctx, db, PolicyRead{Kind: "APPROVAL", Key: key})
	if err != nil {
		return nil, err
	}
	spec, err := parseApproval(row.Spec)
	if err != nil || spec.Company != target.Company || spec.pay == nil {
		return nil, roles.ErrConflict
	}
	// 在相同政策键下也不得借用其他发薪方或币种。
	p := spec.pay
	if p.Group != target.PayGroup || p.Currency != target.Currency || p.Payor != target.Payor {
		return nil, roles.ErrConflict
	}
	return &ent.HcmPerPay{PolicyID: row.ID, PayGroup: p.Group, UnitKey: p.Unit, Currency: p.Currency}, nil
}

// ReuseSalary 只复核既有工资密文的归属、完整性和可用性，不返回金额。
func (p *SalaryPair) ReuseSalary(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment) error {
	v := Vault(ctx)
	if v == nil {
		return ErrVaultUnavailable
	}
	row, err := tx.HcmPerSecret.Query().Where(k.TenantID(job.TenantID), k.PersonID(job.PersonID), k.Item("SALARY"), k.PurgedAtIsNil(), k.ID(p.Before)).ForShare().Only(ctx)
	if ent.IsNotFound(err) || p.Before != p.After {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	// 密钥、金额或摘要无效时不可沿用。
	if _, err = salaryValue(v, row); err != nil {
		return err
	}
	p.Proof = row.Digest
	return nil
}
