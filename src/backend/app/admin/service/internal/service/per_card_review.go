// 核卡只使用资料方在企业锁内按同一事务、核查代次和来源重读的事实。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardReviewKey 逐件核看和同代回收依据。回收作用于该核查整代，不限当前池行。
type CardReviewKey struct {
	Tenant     int64  // 企业
	Book       int64  // 原账套
	Revision   int64  // 换卡修订
	Review     int64  // 待核号
	Generation int32  // 待核代次
	Pool       int64  // 当前来源
	Proof      int64  // 核看证据
	Member     int64  // 实际核对人
	Binding    int64  // 绑定
	Actor      string // 核对人自然人
	Principal  string // 委托人
}

// CardChecks 由核准的资料、权限和核看服务提供，不能用页面字段代替。
type CardChecks interface {
	// ReadCard 按当前来源核实原授权、本人、工作集、逐件展示和识别结论，重评不要求已经核看。
	ReadCard(context.Context, *ent.Tx, CardReviewKey) (CardCheck, error)
	// RevokeCard 作废该代所有链接与核看资格，历史查阅日志只追加。
	RevokeCard(context.Context, *ent.Tx, CardReviewKey) error
}

// cardReview 仅在同一命令中保留已锁原单、核查和核对依据。
type cardReview struct {
	row      *ent.HcmPerReview     // 原申请
	parties  directory.CardParties // 实际参与和回避
	key      CardReviewKey         // 本次核看定位
	decision CardCheck             // 本次有效依据
}

// lockReview 先取统一账号和企业锁，再锁原核查并批量装配参与人。
func (q CardApplication) lockReview(ctx context.Context, tx *ent.Tx) (cardReview, error) {
	a, k := q.Command.Adoption, q.Command.Claim
	if a.Field != "CARD" || k.Book != q.Operator.Actor.BookID {
		return cardReview{}, roles.ErrForbidden
	}
	if err := lockProfileApplication(ctx, tx, q.Operator, a); err != nil {
		return cardReview{}, err
	}
	// 候选及处理人都必须对应当前核查代次和受理版本。
	row, err := tx.HcmPerReview.Query().Where(r.ID(k.ID), r.TenantID(a.Tenant), r.BookID(k.Book), r.RevisionID(*a.Revision), r.Kind("CARD"),
		r.State("PENDING"), r.Generation(k.Generation), r.Version(k.Expected), r.BasisDigest(k.Basis), r.DecidedAtIsNil()).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return cardReview{}, roles.ErrConflict
	}
	if err != nil {
		return cardReview{}, err
	}
	parties, err := directory.LockedCardParties(ctx, tx, q.Operator, row)
	return cardReview{row: row, parties: parties}, err
}

// Candidates 由入池命令在同一事务筛选核准来源，不逐人查库。
func (q CardApplication) Candidates(ctx context.Context, tx *ent.Tx, in []per.ProfileGrant) ([]per.ProfileGrant, error) {
	v, err := q.lockReview(ctx, tx)
	if err != nil {
		return nil, err
	}
	works, err := q.Command.Adoption.VerifyUses(ctx, tx, v.parties.Subject())
	if err != nil {
		return nil, err
	}
	out := make([]per.ProfileGrant, 0, len(in))
	// 每条来源单独覆盖全部工作，保留原顺序。
	for _, g := range in {
		if v.parties.Eligible(g, works) {
			out = append(out, g)
		}
	}
	return out, nil
}

// assess 锁内复验实际登录、任务来源和原申请。缺协作方时不能凭预填结论继续。
func (q CardApplication) assess(ctx context.Context, tx *ent.Tx) (cardReview, error) {
	if q.Checks == nil {
		return cardReview{}, data.ErrPERDependency
	}
	v, err := q.lockReview(ctx, tx)
	if err != nil {
		return cardReview{}, err
	}
	if err = q.requireReviewer(ctx, tx, v.row.TenantID); err != nil {
		return cardReview{}, err
	}
	k := q.Command.Claim
	// 核对本次办理来源及同一份核看输入。
	v.key = CardReviewKey{Tenant: v.row.TenantID, Book: k.Book, Revision: v.row.RevisionID, Review: k.ID, Generation: k.Generation,
		Pool: q.Source.Pool, Proof: k.Proof, Member: k.Member, Binding: k.Binding, Actor: k.Actor, Principal: k.Principal}
	v.decision, err = q.Checks.ReadCard(ctx, tx, v.key)
	if err != nil {
		return cardReview{}, err
	}
	return v, v.validate(q)
}

// requireReviewer 实际操作身份和同代任务来源都须与认领信息一致。
func (q CardApplication) requireReviewer(ctx context.Context, tx *ent.Tx, tenant int64) error {
	k, o := q.Command.Claim, q.Operator
	if k.Binding != o.Binding || k.Member != int64(o.Actor.MembershipID) || k.Actor != o.Person {
		return roles.ErrForbidden
	}
	return q.Source.Require(ctx, tx, tenant, k)
}

// validate 失权重评允许本人权限已经失效，但不能改用另一人的获权结论。
func (v cardReview) validate(q CardApplication) error {
	f, g, k := v.decision.Frozen.Scope, v.decision.Checker, q.Command.Claim
	maker := f.Submitter
	if maker.Member != v.row.MemberID || maker.Binding != v.row.BindingID || maker.Actor != v.row.ActorKey || maker.Principal != cardPrincipal(v.row) {
		return roles.ErrConflict
	}
	// 原提交依据必须属于当前员工和核对事项。
	if f.Subject != v.parties.Subject() || f.Book != v.row.BookID || f.Revision != v.row.RevisionID || f.Tenant != v.row.TenantID || f.Basis != k.Basis {
		return roles.ErrConflict
	}
	if g.Member != k.Member || g.Binding != k.Binding || g.Actor != k.Actor || g.Principal != k.Principal || g.Authority != q.Source.Key {
		return roles.ErrForbidden
	}
	return nil
}

// cardPrincipal 直接提交的经办没有被代理人。
func cardPrincipal(r *ent.HcmPerReview) string {
	if r.PrincipalKey == nil {
		return ""
	}
	return *r.PrincipalKey
}

// Decision 返回当前检查结论，调用方据此重核回收或继续确认。
func (q CardApplication) Decision(ctx context.Context, tx *ent.Tx) (string, error) {
	v, err := q.assess(ctx, tx)
	if err != nil {
		return "", err
	}
	return v.next(), nil
}

// next 先废止依据变化的申请，纯回避或失权才保留原申请换代。
func (v cardReview) next() string {
	state := v.decision.Next()
	if state != "INVALID" && !v.parties.Eligible(v.decision.Checker, v.decision.Current.Scope.Works) {
		return "REASSIGN"
	}
	return state
}
