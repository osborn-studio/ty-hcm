// Package grantbasis 在平台原授权事务内记录已核来源，未知的来源单独待核。
package grantbasis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 三类授权各有独立主键空间，不能只凭编号认领原件。
const (
	Assignment = "ASSIGNMENT"   // 成员角色分配
	Direct     = "DIRECT_GRANT" // 个人授权
	Delegation = "DELEGATION"   // 已批准的委托
)

// ErrSource 不向平台返回人员、凭据或文件原文。
var ErrSource = errors.New("授权来源缺失或已变化，请核对原账套的批准依据")

// Grant 只接收锁内已确认的授权原件、受理命令和身份。
type Grant struct {
	Tenant, Book int64     // 原企业和原账套
	Kind         string    // 原授权表类别
	Row, Binding int64     // 原记录和获授权时的人员绑定
	Command      int64     // 本次真实授予命令
	At           time.Time // 锁内登记时刻，预约另受原表有效期限制
}

// basis 来源从核准登记时起可查，原授权的有效窗口仍独立生效。
func (g Grant) basis(tx *ent.Tx, state, proof string) *ent.HcmPerGrantBasisCreate {
	return tx.HcmPerGrantBasis.Create().SetTenantID(g.Tenant).SetBookID(g.Book).
		SetKind(state).SetGrantRowID(g.Row).SetBindingID(g.Binding).SetStartAt(g.At).
		SetSourceKey(g.Kind).SetState(state).SetProofRef(proof)
}

// Record 同一批次按各自命令登记，不采用账号名推测工作归属。
func Record(ctx context.Context, tx *ent.Tx, grants []Grant) error {
	if len(grants) == 0 {
		return nil
	}
	rows := make([]*ent.HcmPerGrantBasisCreate, 0, len(grants))
	// 待核只记录受理号，不把经办人填写的理由作为核准证据。
	for _, g := range grants {
		if g.Binding <= 0 || g.Row <= 0 || g.Command <= 0 || g.At.IsZero() {
			return ErrSource
		}
		rows = append(rows, g.basis(tx, "PENDING", fmt.Sprintf("command:%d", g.Command)))
	}
	return tx.HcmPerGrantBasis.CreateBulk(rows...).Exec(ctx)
}
