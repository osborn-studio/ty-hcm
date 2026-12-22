// 直授记录保存平台真实菜单、权限点和完整受控资料，不创建业务角色。
package directgrant

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"

	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// insert 用核准事项申请真实的业务菜单和权限关系。
func (c change) insert(ctx context.Context, tx *ent.Tx) (*ent.HcmDirectGrant, error) {
	link, err := scopeitem.Ensure(ctx, tx, scopeitem.Item{Resource: c.item.Resource, Action: c.item.Action, Name: c.item.Name})
	if err != nil {
		return nil, err
	}
	// 完整条件同时写入同一条直授，禁止混用角色和其他来源。
	r := tx.HcmDirectGrant.Create().SetTenantID(int64(c.Actor.TenantID)).SetBookID(c.Actor.BookID).SetUserID(c.Target).
		SetMembershipID(c.Membership).SetBindingID(c.Binding).SetAssignedBy(int64(c.Actor.UserID)).SetCreatedAt(c.Now).
		SetMenuEnabled(true).SetMenuID(link.MenuID).SetPermissionID(link.PermissionID).SetEffect(c.effect).
		SetItemID(c.item.ID).SetResourceCode(c.item.Resource).SetActionCode(c.item.Action).SetReason(c.input.Reason)
	if err = c.profile(r); err != nil {
		return nil, err
	}
	if err = c.object(r); err != nil {
		return nil, err
	}
	return r.SetDateFrom(c.first).SetDateTo(c.last).SetValidFrom(c.start).SetValidUntil(c.end).Save(ctx)
}

// profile 默认无状态业务也必须显式保存其空字段集和唯一状态。
func (c change) profile(r *ent.HcmDirectGrantCreate) error {
	p, err := scopecatalog.NormalizeProfile(c.item.Profile)
	if err != nil {
		return roles.ErrInvalid
	}
	fields, err := json.Marshal(p.Fields)
	if err != nil {
		return err
	}
	states, err := json.Marshal(p.States)
	if err != nil {
		return err
	}
	// 有流程时节点与动作一起写入。
	if p.Flow != "" {
		r.SetFlowAction(p.Flow).SetNodeCode(p.Node)
	}
	r.SetStateSet(states).SetFieldPolicy(fields)
	return nil
}

// object 一笔授权只固定一个末级对象及其工资组，存储格式沿用核准上限。
func (c change) object(r *ent.HcmDirectGrantCreate) error {
	o := c.obj
	limit := scopelimit.Object{Kind: o.Kind, Key: o.Key, Group: o.Group, Source: c.Catalog.Version}
	raw, err := json.Marshal([]scopelimit.Object{limit})
	if err != nil {
		return err
	}
	r.SetScopeKind(o.Kind).SetScopeKey(o.Key).SetSourceVersion(limit.Source).SetObjectID(o.ID).SetCeiling(raw)
	if o.Group != "" {
		r.SetGroupKey(o.Group)
	}
	return nil
}
