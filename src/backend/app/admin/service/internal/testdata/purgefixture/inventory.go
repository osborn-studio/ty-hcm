// Package purgefixture 仅供合成清除测试共享，不接入应用装配。
package purgefixture

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// Inventory 合成库仅有原始载体，指定位置可模拟证据缺口。
type Inventory struct {
	Missing per.PurgeLocation // 无法盘点的位置
}

// Inspect 一次返回已核的独立位置，原件由本次事务处理。
func (i Inventory) Inspect(_ context.Context, _ *ent.Tx, q per.PurgeSubject) ([]per.PurgeFinding, error) {
	var out []per.PurgeFinding
	for bit := per.OriginalSecret; bit <= per.RecoveryCopy; bit <<= 1 {
		if bit == i.Missing {
			continue
		}
		result := "ABSENT"
		if bit == per.OriginalSecret {
			result = "ORIGINAL"
		}
		out = append(out, per.PurgeFinding{Subject: q, Location: bit, Result: result, Proof: "synthetic-audit"})
	}
	return out, nil
}
