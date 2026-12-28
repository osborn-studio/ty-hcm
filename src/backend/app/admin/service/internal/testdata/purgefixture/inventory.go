// Package purgefixture 仅供合成清除测试共享，不接入应用装配。
package purgefixture

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// Inventory 合成库仅有原始载体，指定位置可模拟证据缺口。
type Inventory struct {
	Original string            // 反例可指定与实际载体矛盾的盘点结论
	Missing  per.PurgeLocation // 无法盘点的位置
}

// Inspect 一次返回已核的独立位置，原件由本次事务处理。
func (i Inventory) Inspect(ctx context.Context, tx *ent.Tx, q per.PurgeSubject) ([]per.PurgeFinding, error) {
	original, err := i.original(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	// 除已声明缺口外逐处提供凭据。
	var out []per.PurgeFinding
	for bit := per.OriginalSecret; bit <= per.RecoveryCopy; bit <<= 1 {
		if bit == i.Missing {
			continue
		}
		result := "ABSENT"
		if bit == per.OriginalSecret {
			result = original
		}
		out = append(out, per.PurgeFinding{Subject: q, Location: bit, Result: result, Proof: "synthetic-audit"})
	}
	return out, nil
}

// original 合成原件以本件实际行版为准，已清重放不能再声称尚有原件。
func (i Inventory) original(ctx context.Context, tx *ent.Tx, q per.PurgeSubject) (string, error) {
	if i.Original != "" {
		return i.Original, nil
	}
	row, err := tx.HcmPerSecret.Query().Where(s.ID(q.Key.ID), s.TenantID(q.Key.Tenant), s.UID(q.Key.UID), s.Version(q.Version), s.EraseEpoch(q.Key.Epoch)).Select(s.FieldEraseState).Only(ctx)
	if err != nil {
		return "", err
	}
	if row.EraseState == "PURGED" {
		return "CLEARED", nil
	}
	return "ORIGINAL", nil
}
