// 处置和接手的说明只通过受控装配密封，缺少企业加密设施时拒绝写入。
package perstore

import (
	"context"
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// personnelVaultKey 只允许受控装配注入，不能从页面或请求头指定。
type personnelVaultKey struct{}

// WithPersonnelVault 在进程内提供已经核准的企业密封设施。
func WithPersonnelVault(ctx context.Context, vault *per.Envelope) context.Context {
	return context.WithValue(ctx, personnelVaultKey{}, vault)
}

// RecordReason 不向事件、回执或错误写入说明原文。
func RecordReason(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, reason string) (int64, error) {
	v, _ := ctx.Value(personnelVaultKey{}).(*per.Envelope)
	if reason == "" {
		return 0, flow.ErrForbidden
	}
	if v == nil {
		return 0, flow.ErrVaultUnavailable
	}
	ref := per.SecretRef{Tenant: cmd.TenantID, UID: rand.Text(), Item: "DECISION_REASON", Version: v.Version()}
	newer, err := tx.HcmPerSecret.Query().Where(k.TenantID(ref.Tenant), k.Item(ref.Item), k.KeyVersionGT(ref.Version)).Exist(ctx)
	if err != nil {
		return 0, err
	}
	if newer {
		return 0, flow.ErrConflict
	}
	raw, err := v.Seal(ref, []byte(reason))
	if err != nil {
		return 0, err
	}
	row, err := tx.HcmPerSecret.Create().SetTenantID(ref.Tenant).SetUID(ref.UID).SetItem(ref.Item).SetCommandID(cmd.ID).
		SetCipher(raw).SetKeyVersion(ref.Version).SetDigest(digest(raw)).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}
