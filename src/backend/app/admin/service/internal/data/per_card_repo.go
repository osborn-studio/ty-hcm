// 双人核卡通过与整版资料切换共用发单事务，核对失败不得只切换部分用途。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReviewClaim 核权后的当前办理凭据，不从客户端接受复核人或证据标识。
type ReviewClaim struct {
	Source     string // 本次获准池行的来源键
	ID         int64  // 待核事项
	Book       int64  // 办理账套
	Expected   int64  // 待核版本
	Generation int32  // 当前核对代次
	Basis      string // 本次冻结资料、原值、资产和范围的摘要
	Proof      int64  // 本次实际核看证据
	Member     int64  // 核对成员
	Binding    int64  // 当前账号绑定
	Actor      string // 核对人
	Principal  string // 代理来源，自办为空
}

// CardCommand 现值引用指向已密封的整卡及照片版本。
type CardCommand struct {
	Reason   *int64          // 本代核实经过，普通人工核对可为空
	Manual   bool            `json:"-"` // 由服务重读本次识别依据，人工核实不要求额外写说明。
	Adoption ProfileAdoption // 仅待核修订核准后采用
	Claim    ReviewClaim     // 当前任务的实际核对人
}

// ConfirmCard 由核对服务在重算全部工作和实际证据后调用，冲突必须整笔回滚。
func ConfirmCard(ctx context.Context, tx *ent.Tx, in CardCommand) error {
	a, k := in.Adoption, in.Claim
	if tx == nil || a.Field != "CARD" || !a.valid() || !k.valid() {
		return roles.ErrInvalid
	}
	proof := reviewProofScope{tenant: a.Tenant, book: k.Book, revision: *a.Revision, member: k.Member, binding: k.Binding, actor: k.Actor, principal: k.Principal}
	if err := proof.verify(ctx, tx, k.Proof); err != nil {
		return err
	}
	// 当前代次只有一个胜者，只有其写入的核对意见可以保留。
	update := tx.HcmPerReview.Update().Where(r.TenantID(a.Tenant), r.BookID(k.Book), r.ID(k.ID),
		r.Version(k.Expected), r.Generation(k.Generation), r.RevisionID(*a.Revision), r.Kind("CARD"),
		r.State("PENDING"), r.BasisDigest(k.Basis), r.DecidedAtIsNil(), r.CheckActorKeyIsNil())
	update.SetNillableReasonRef(in.Reason)
	if in.Manual {
		update.SetPhotoState("MANUAL")
	}
	if err := k.recordCard(ctx, update, a); err != nil {
		return err
	}
	_, err := AdoptProfile(ctx, tx, a)
	return err
}

// valid 任务、人员和核实依据缺一不可。
func (k ReviewClaim) valid() bool {
	return k.Proof > 0 && k.assigned()
}

// assigned 尚未查看照片时也要能在原来源下收回办理资格。
func (k ReviewClaim) assigned() bool {
	return k.ID > 0 && k.Book > 0 && k.Expected > 0 && k.Generation > 0 && digestOK(k.Basis) &&
		k.Member > 0 && k.Binding > 0 && k.Actor != "" && k.Principal != k.Actor
}

// recordCard 再次核对登记在案的经办及代理，别名回避由上层持锁完成。
func (k ReviewClaim) recordCard(ctx context.Context, u *ent.HcmPerReviewUpdate, a ProfileAdoption) error {
	persons := []string{k.Actor}
	if k.Principal != "" {
		persons = append(persons, k.Principal)
		u.SetCheckPrincipalKey(k.Principal)
	}
	// 原任务未入池时不伪造来源；已入池的真实核对保留获胜来源。
	if k.Source != "" {
		u.SetSourceKey(k.Source)
	}
	// 抢占时再次排除提交人和代理来源。
	n, err := u.Where(r.ActorKeyNotIn(persons...), r.Or(r.PrincipalKeyIsNil(), r.PrincipalKeyNotIn(persons...))).
		SetCheckMemberID(k.Member).SetCheckBindingID(k.Binding).SetCheckActorKey(k.Actor).SetCheckCommandID(a.Command).
		SetProofID(k.Proof).SetVerdict("CONFIRMED").SetState("PASSED").SetDecidedAt(a.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return roles.ErrConflict
	}
	return nil
}
