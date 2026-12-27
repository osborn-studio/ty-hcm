// 命令说明只通过受控装配密封，缺少企业加密设施时拒绝写入。
package perstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// decisionReason 只允许持久化处置命令对应的说明。
const decisionReason = "DECISION_REASON"

// ErrVaultUnavailable 是仓储依赖故障，沿用人员服务的 503 映射，不当作权限冲突。
var ErrVaultUnavailable = errors.New("人员资料密封服务暂不可用")

// WithPersonnelVault 兼容旧的单用途调用，不覆盖已有企业簿或缺钥时的停办决定。
func WithPersonnelVault(ctx context.Context, vault *per.Envelope) context.Context {
	if Vault(ctx) != nil {
		return ctx
	}
	return WithEnterpriseVault(ctx, decisionOnly{vault})
}

// decisionOnly 只保留旧入口原有的处置说明写入能力。
type decisionOnly struct {
	vault *per.Envelope // 已核准的单一企业和版本。
}

// Reader 单用途写入入口不授予资料回读权。
func (decisionOnly) Reader(int64, string, int32) *per.Envelope {
	return nil
}

// Writer 仅兼容入口在此复核更高版，正式装配由 0019 统一处理退钥互斥和查版。
func (d decisionOnly) Writer(ctx context.Context, tx *ent.Tx, tenant int64, item string) (*per.Envelope, error) {
	if item != decisionReason || d.vault == nil || tx == nil {
		return nil, ErrVaultUnavailable
	}
	// 旧调用仍须拒绝已提交更高版的同用途写入。
	newer, err := tx.HcmPerSecret.Query().Where(k.TenantID(tenant), k.Item(item), k.KeyVersionGT(d.vault.Version())).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if newer {
		return nil, flow.ErrConflict
	}
	return d.vault, nil
}

// RecordReason 命令、密文和本件用途同事务保存，不向事件、回执或错误写入说明原文。
func RecordReason(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, reason string) (int64, error) {
	// 核验权限前置条件和依赖，只将密文交给仓储。
	ref, raw, err := sealReason(ctx, tx, cmd, reason)
	if err != nil {
		return 0, err
	}
	if cmd.BookID == nil || cmd.CreatedAt.IsZero() {
		return 0, flow.ErrConflict
	}
	// 摘要只覆盖随机密文，与重封后的验读格式相同。
	row, err := tx.HcmPerSecret.Create().SetTenantID(ref.Tenant).SetUID(ref.UID).SetItem(ref.Item).SetCommandID(cmd.ID).
		SetCipher(raw).SetKeyVersion(ref.Version).SetDigest(digest(raw)).Save(ctx)
	if err != nil {
		return 0, err
	}
	// 说明属于原命令，不虚构人员、原单或证卡保存期限。
	err = tx.HcmPerRetention.Create().SetTenantID(cmd.TenantID).SetBookID(*cmd.BookID).SetSecretID(row.ID).
		SetScopeKey(fmt.Sprintf("%s/%d", ref.Item, cmd.ID)).SetFromAt(cmd.CreatedAt).SetState("OPEN").Exec(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// reasonItem 只按服务端已持久化的指定或权限设置命令选择字段说明密钥。
func reasonItem(cmd *ent.HcmCommand) string {
	if cmd.ActionCode == "PER_STEWARDS_SET" || cmd.ActionCode == "PER_FIELDS_SAVE" {
		return "FIELD_REASON"
	}
	return decisionReason
}

// sealReason 不可办理的说明和缺失的密封设施均在访问数据库前拒绝。
func sealReason(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, reason string) (per.SecretRef, []byte, error) {
	if reason == "" {
		return per.SecretRef{}, nil, flow.ErrForbidden
	}
	// 已在原命令事务内，只使用命令所属企业的登记。
	facility := Vault(ctx)
	if facility == nil {
		return per.SecretRef{}, nil, ErrVaultUnavailable
	}
	item := reasonItem(cmd)
	v, err := facility.Writer(ctx, tx, cmd.TenantID, item)
	if err != nil {
		return per.SecretRef{}, nil, err
	}
	if v == nil {
		return per.SecretRef{}, nil, ErrVaultUnavailable
	}
	// 查版通过后绑定用途和唯一编号，及时清空密封所用的说明副本。
	ref := per.SecretRef{Tenant: cmd.TenantID, UID: rand.Text(), Item: item, Version: v.Version()}
	body := []byte(reason)
	defer clear(body)
	raw, err := v.Seal(ref, body)
	return ref, raw, err
}
