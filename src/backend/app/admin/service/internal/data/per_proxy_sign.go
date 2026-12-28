// 正式代录提交与原材料、经办人及确认状态在同一事务关联。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// signProxy 只在经办人明确提交后追加本版决定。保存草稿既不等同签署也不恢复旧确认。
func (m ProxyMaterials) signProxy(ctx context.Context, tx *ent.Tx, k reviewDocket) error {
	q := m.Review
	if q.Action != "PROXY_SUBMIT" {
		return nil
	}
	d, err := tx.HcmPerDocket.Get(ctx, k.row.ID)
	if err != nil {
		return err
	}
	return m.appendSignature(ctx, tx, d)
}

// appendSignature 核实送核后的修订与本次命令属于同一经办人。
func (m ProxyMaterials) appendSignature(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	q := m.Review
	c, err := tx.HcmCommand.Get(ctx, q.Command)
	if err != nil {
		return err
	}
	// 正式命令以当次账号、成员和绑定组成审计键，操作人已由 proxyWriter 核实。
	audited := fmt.Sprintf("u:%d:m:%d:b:%d", m.Store.Session.UserID, q.Member, q.Binding)
	if d.Stage != "VERIFY" || d.RevisionID != q.Target.Revision || c.ActorKey != q.Actor && c.ActorKey != audited || c.RequestDigest != q.Digest {
		return roles.ErrConflict
	}
	// 核对原绑定与经办签署，不把委托人替换成发起者。
	a := flow.Actor{MemberID: uint32(q.Member), BindingID: q.Binding, PersonKey: q.Actor}
	event := perstore.ProxyEvent{Actor: a, Command: c}
	if err = m.proxyKind(ctx, tx, d, &event); err != nil {
		return err
	}
	return event.Append(ctx, tx, d)
}

// proxyKind 历史版是本次更正的唯一前件，不能通过再称首次代录消除异议。
func (m ProxyMaterials) proxyKind(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, event *perstore.ProxyEvent) error {
	seen, err := tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID), e.EventKey("ENTRY_PROXY")).Exist(ctx)
	if err != nil {
		return err
	}
	if seen {
		event.Action = per.ProxyAction{Kind: "EDIT", ReasonRef: m.Correction, Checked: m.Disputed}
		return nil
	}
	var f FormContent
	if json.Unmarshal(d.Form, &f) != nil || f.ProxyBy <= 0 || f.ProxyAt == nil || f.Reason <= 0 {
		return roles.ErrConflict
	}
	// 只取发起时独立密封的原因类别，审批与现场再次按用途核权。
	event.Action = per.ProxyAction{Kind: "START", ReasonRef: f.Reason}
	event.Reason, err = m.proxyReason(ctx, tx, d, f.Reason)
	return err
}

// proxyReason 读取本单、本人的代录说明。未接资料依赖、密文撤用或作用域错误均须回滚。
func (m ProxyMaterials) proxyReason(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, id int64) (string, error) {
	if err := m.Store.EntryMaterials(d.TenantID, "REASON"); err != nil {
		return "", err
	}
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.ID(id), s.CaseID(d.CaseID), s.Item("REASON"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil()).ForShare().Only(ctx)
	if err != nil {
		return "", err
	}
	use, err := m.Store.Uses.current(ctx, tx, SecretRead{Ref: reference(row), Book: d.BookID, Scope: "entry/proxy"})
	if err != nil {
		return "", err
	}
	// 不能移用其他登记的原因或者使用已到期的依据。
	if !usable(use) || !viewID(use.CaseID, d.CaseID) || use.SubjectKey == nil || *use.SubjectKey != d.SubjectKey || use.CompanyKey == nil || *use.CompanyKey != d.CompanyKey {
		return "", roles.ErrConflict
	}
	return m.reasonCategory(row)
}

// reasonCategory 说明正文仅在原有受控资料中保留。
func (m ProxyMaterials) reasonCategory(row *ent.HcmPerSecret) (string, error) {
	raw, err := m.Store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	var reason struct {
		Kind   string // 发单时的原因类别
		Detail string // 其他原因说明
	}
	if json.Unmarshal(raw, &reason) != nil || reason.Kind == "OTHER" && reason.Detail == "" {
		return "", roles.ErrConflict
	}
	return reason.Kind, nil
}
