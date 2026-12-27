// 处置和接手的说明只通过受控装配密封，缺少企业加密设施时拒绝写入。
package perstore

import (
	"context"
	"crypto/rand"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// personnelVaultKey 只允许受控装配注入，不能从页面或请求头指定。
type personnelVaultKey struct{}

// ErrVaultUnavailable 是仓储依赖故障，沿用人员服务的 503 映射，不当作权限冲突。
var ErrVaultUnavailable = errors.New("人员资料密封服务暂不可用")

// WithPersonnelVault 在进程内提供已经核准的企业密封设施。
func WithPersonnelVault(ctx context.Context, vault *per.Envelope) context.Context {
	return context.WithValue(ctx, personnelVaultKey{}, vault)
}

// RecordReason 不向事件、回执或错误写入说明原文。
func RecordReason(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, reason string) (int64, error) {
	// 核验权限前置条件和依赖，只将密文交给仓储。
	ref, raw, err := sealReason(ctx, tx, cmd, reason)
	if err != nil {
		return 0, err
	}
	// 密文和摘要随命令同事务保存。
	row, err := tx.HcmPerSecret.Create().SetTenantID(ref.Tenant).SetUID(ref.UID).SetItem(ref.Item).SetCommandID(cmd.ID).
		SetCipher(raw).SetKeyVersion(ref.Version).SetDigest(digest(raw)).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// sealReason 不可办理的说明和缺失的密封设施均在访问数据库前拒绝。
func sealReason(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, reason string) (per.SecretRef, []byte, error) {
	if reason == "" {
		return per.SecretRef{}, nil, flow.ErrForbidden
	}
	// 未装配时不生成关联编号。
	v, _ := ctx.Value(personnelVaultKey{}).(*per.Envelope)
	if v == nil {
		return per.SecretRef{}, nil, ErrVaultUnavailable
	}
	// 绑定本企业用途，已轮替的旧密钥不能用于新处置。
	ref := per.SecretRef{Tenant: cmd.TenantID, UID: rand.Text(), Item: "DECISION_REASON", Version: v.Version()}
	newer, err := tx.HcmPerSecret.Query().Where(k.TenantID(ref.Tenant), k.Item(ref.Item), k.KeyVersionGT(ref.Version)).Exist(ctx)
	if err != nil {
		return per.SecretRef{}, nil, err
	}
	if newer {
		return per.SecretRef{}, nil, flow.ErrConflict
	}
	raw, err := v.Seal(ref, []byte(reason))
	return ref, raw, err
}
