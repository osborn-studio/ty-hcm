// 命令核准后只接收同一事务内已验证和密封的资料版本，不能用客户端状态直接换版。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileApplication 经办直改或执行原批准时的受控范围，不含任何原文。
type ProfileApplication struct {
	Materials func(context.Context, *ent.Tx, ProfileDecision, data.ProfileAdoption) error // 复验资料、操作者授权及采用引用
	Operator  data.EntryOperator                                                          // 当前办理人
	Decision  ProfileDecision                                                             // 原冻结和本次重核结果
	Version   data.ProfileAdoption                                                        // 已密封新版本与用途
}

// Apply 在命令事务的取锁点调用，任何一个公司失效都必须回滚。
func (a ProfileApplication) Apply(ctx context.Context, tx *ent.Tx) error {
	now, v := a.Decision.Current, a.Version
	if a.Decision.Field != v.Field || v.Field == "CARD" || now.EntrySubmitted {
		return roles.ErrConflict
	}
	if err := lockProfileApplication(ctx, tx, a.Operator, v); err != nil {
		return err
	}
	if err := now.verifyUses(ctx, tx, v); err != nil {
		return err
	}
	// 冻结之后也可能有新核实的别名，采用与终审按同一份人员关系回避。
	archive := directory.ProfileArchive{Ctx: ctx, Tx: tx}
	aliases, err := archive.CurrentAliases(a.Operator.Actor)
	if err != nil {
		return err
	}
	a.Decision.Current.Aliases = aliases
	if err := a.permitted(archive); err != nil {
		return err
	}
	return a.adopt(ctx, tx)
}

// adopt 核实受控资料和所选密封引用后才能切换现用版本。
func (a ProfileApplication) adopt(ctx context.Context, tx *ent.Tx) error {
	v := a.Version
	if a.Materials == nil {
		return data.ErrPERDependency
	}
	if err := a.Materials(ctx, tx, a.Decision, v); err != nil {
		return err
	}
	// 申请到采用之间可能出现新的跨档命中，不能只用提交时的查重结论。
	if v.Field == "ID" {
		if err := v.RequireDocumentOwner(ctx, tx); err != nil {
			return err
		}
	}
	_, err := data.AdoptProfile(ctx, tx, v)
	return err
}

// lockProfileApplication 只有电话可直接生效，核卡与审批必须关联独立修订。
func lockProfileApplication(ctx context.Context, tx *ent.Tx, o data.EntryOperator, v data.ProfileAdoption) error {
	if v.Tenant != int64(o.Actor.TenantID) || !o.At.Equal(v.At) || v.Person <= 0 {
		return roles.ErrForbidden
	}
	var rev int64
	if v.Revision != nil {
		rev = *v.Revision
	}
	if v.Field != "PHONE" && rev <= 0 || v.Field == "PHONE" && v.Revision != nil {
		return roles.ErrConflict
	}
	return o.Lock(ctx, tx, rev, []int64{v.Person})
}

// verifyUses 对照锁内工作，不允许删减当前授权要覆盖的账套或公司。
func (k ProfileContext) verifyUses(ctx context.Context, tx *ent.Tx, v data.ProfileAdoption) error {
	ids, err := v.VerifyUses(ctx, tx, k.Subject)
	if err != nil {
		return err
	}
	if k.Tenant != v.Tenant || !per.SameProfileWorks(k.Works, ids) || v.Revision != nil && k.Revision != *v.Revision {
		return roles.ErrConflict
	}
	return nil
}

// permitted 姓名和证件按原修订同时复核提交和批准，阻碍后不能改换两方之一。
func (a ProfileApplication) permitted(archive directory.ProfileArchive) error {
	p, o := a.Decision, a.Operator
	k, g := p.Current, p.Current.Submitter
	if k.Book != o.Actor.BookID {
		return roles.ErrForbidden
	}
	if p.Field == "PHONE" {
		if !k.allows("changePhone") || !sameOperator(o, g) {
			return roles.ErrForbidden
		}
		return nil
	}
	return p.approvedGrant(archive)
}

// approvedGrant 审批后须继续核对原授权，不能换一名提交人。
func (p ProfileDecision) approvedGrant(archive directory.ProfileArchive) error {
	k, g := p.Current, p.Current.Submitter
	key := per.ApprovalKey{Tenant: k.Tenant, Book: k.Book, Revision: k.Revision, Kind: p.Field}
	saved, err := archive.ReadSubmission(key)
	if err != nil || !saved.Grant.SameAuthority(g) {
		return roles.ErrConflict
	}
	p.Archive = archive
	if p.Next() != "APPLY" {
		return roles.ErrConflict
	}
	return nil
}

// sameOperator 只接受登录时核准的本人办理，不用接手身份替换原授权。
func sameOperator(o data.EntryOperator, g per.ProfileGrant) bool {
	return g.Member == int64(o.Actor.MembershipID) && g.Binding == o.Binding && g.Actor == o.Person && g.SameAuthority(g)
}
