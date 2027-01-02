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
	Person       string    // 事务内原绑定的人员键
	Intent       string    // 原请求摘要
	From         string    // 当次生效时刻，空值表示即时
	At           time.Time // 锁内登记时刻，预约另受原表有效期限制
	Deny         bool      // 明确拒绝立即生效，不需要正面核准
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
	list, err := approvals()
	if err != nil {
		return err
	}
	batch := registration{tx: tx, target: grants[0]}
	// 每条分配有独立的意图，不把同批另一项的工作作为依据。
	for _, g := range grants {
		if err = batch.add(g, matched(list, g)); err != nil {
			return err
		}
	}
	return batch.save(ctx)
}

// matched 核准件须与企业、账套、受让人和授权类别全部相符，否则视为没有核准。
func matched(list map[string]Approval, g Grant) Evidence {
	a := list[g.Intent]
	if a.Tenant != g.Tenant || a.Book != g.Book || a.Person != g.Person || a.Kind != g.Kind {
		return Evidence{}
	}
	return a.Evidence
}

// Approved 接收平台已双核的事后补件或已批准的委托事实，不接受用户提交的说明。
func Approved(ctx context.Context, tx *ent.Tx, g Grant, e Evidence) error {
	batch := registration{tx: tx, target: g}
	if err := batch.add(g, e); err != nil {
		return err
	}
	return batch.save(ctx)
}

// registration 同一账套、同一受让对象的多项划分，工作按批读取。
type registration struct {
	pending bool                          // 本次办理缺批准件时需检查是否已经切换
	tx      *ent.Tx                       // 外层平台授权事务
	target  Grant                         // 批次首件限定身份
	bases   []*ent.HcmPerGrantBasisCreate // 独立、待核及工作依据
	work    []workSource                  // 待核对的工作明细
}

// add 唯有批准件明确给出独立依据才跳过工作校验。
func (b *registration) add(g Grant, e Evidence) error {
	t := b.target
	if g.Tenant != t.Tenant || g.Book != t.Book || g.Person != t.Person || g.Binding != t.Binding || !g.valid() {
		return ErrSource
	}
	switch {
	case e.Proof == "" && len(e.Jobs) == 0 && !e.Independent:
		// 待核只记录受理号，不把经办人填写的理由作为核准证据。明确拒绝只收紧权限，缺核准件也照常登记。
		b.pending = b.pending || !g.Deny
		b.bases = append(b.bases, g.basis(b.tx, "PENDING", fmt.Sprintf("command:%d", g.Command)))
	case !e.Valid():
		return ErrSource
	case e.Independent:
		b.bases = append(b.bases, g.basis(b.tx, "INDEPENDENT", e.Proof))
	default:
		for _, job := range e.Jobs {
			b.work = append(b.work, workSource{g, job, e.Proof})
		}
	}
	return nil
}

// valid 未绑定首管由独立的管理登记处理。
func (g Grant) valid() bool {
	return g.Tenant > 0 && g.Book > 0 && g.Binding > 0 && g.Person != "" && g.Row > 0 && g.Command > 0 && !g.At.IsZero() &&
		(g.Kind == Assignment || g.Kind == Direct || g.Kind == Delegation)
}

// save 先写核实的工作链接，再把依据与链接主键逐一固定。
func (b *registration) save(ctx context.Context) error {
	if b.pending {
		strict, err := Required(ctx, b.tx.Client(), b.target.Tenant)
		if err != nil {
			return err
		}
		if strict {
			return ErrSource
		}
	}
	// 受控工作集合全部关联成功后再写依据。
	if len(b.work) > 0 {
		if err := b.writeWork(ctx); err != nil {
			return err
		}
	}
	return b.tx.HcmPerGrantBasis.CreateBulk(b.bases...).Exec(ctx)
}
