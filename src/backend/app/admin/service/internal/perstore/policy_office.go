// 政策办理只接收授权会话和已持有账号、企业锁的事务，不替调用方提交。
package perstore

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PolicySession 只由锁内复验通过的会话构造，不接受文件指定的操作人。
type PolicySession struct {
	Tenant  int64                    // 授权企业
	Book    int64                    // 办理账套
	User    int64                    // 当前账号
	Binding int64                    // 当前生效绑定
	Now     time.Time                // 锁内数据库时刻
	Permit  PolicyPermit             // 本次会话锁内授权，缺失时拒绝
	Qualify func(PolicyRoute) bool   // 再核当前有效节点处理人
	Impact  func(PolicyImpact) error // 已批准预约和未办结单的锁内复核
}

// PolicyPermit 由授予目录在当前事务核对整份配置的权限，不能按门店拆开拼权。
type PolicyPermit func(context.Context, *ent.Tx, PolicyGrant) bool

// PolicyGrant 只提供相应操作和生效范围，不向授权方暴露原始配置。
type PolicyGrant struct {
	Actor   string  // 锁内归并后的经办自然人
	Maker   string  // 核对时从待核原件取得的准备人
	Tenant  int64   // 企业
	Book    int64   // 当前账套
	User    int64   // 真实账号
	Binding int64   // 核实的自然人绑定
	Action  string  // 准备或独立核对
	Kind    string  // 政策类别
	Key     string  // 受控规则键
	Subtype string  // 子类
	Company string  // 作用公司
	Books   []int64 // 所有适用账套
	Units   []int64 // 涉及的全部组织
}

// PolicyDraft 只有首次提交可以提供内容，决定时只能引用冻结版。
type PolicyDraft struct {
	Kind     string // 已登记类别
	Key      string // 企业内规则键
	Revision int64  // 比同键所有历史修订更新
	From     string // 首个适用日
	Until    string // 首个不适用日，空为开放
	Proof    string // 核准依据引用
	Spec     []byte // 白名单配置
}

// PolicyDecision 核对时须明确指出正在审阅的版本与预期前件。
type PolicyDecision struct {
	Kind     string // 类别
	Key      string // 企业内规则键
	ID       int64  // 待核原号
	Revision int64  // 冻结修订
	Version  int64  // 状态版本
	Digest   string // 当事人已核对的摘要
	Previous int64  // 预计被收口或作废的原号，首版为零
	Void     bool   // 已明确批准同日作废
	Decline  bool   // 拒绝待核件，不改变生效版
}

// policyDesk 不跨事务保存查得的版本、身份或引用。
type policyDesk struct {
	PolicySession                     // 经办身份
	ctx           context.Context     // 当前命令上下文
	tx            *ent.Tx             // 唯一的发布事务
	key           policyScope         // 按登录企业核准的业务键
	rows          []*ent.HcmPerPolicy // 同键全版，按修订升序
	prior         *ent.HcmPerPolicy   // 最后有效版
	next          *ent.HcmPerPolicy   // 唯一待核件
	actor         string              // 当前自然人
	maker         string              // 原准备人
}

// lock 调用方已按平台顺序锁定账号。企业行覆盖首版空集和并发发单，随后取同键全版锁。
func (s PolicySession) lock(ctx context.Context, tx *ent.Tx, key policyScope) (*policyDesk, error) {
	if tx == nil || !key.valid() || s.Book < 1 || s.User < 1 || s.Binding < 1 || s.Now.IsZero() {
		return nil, roles.ErrInvalid
	}
	if _, err := tx.HcmTenantGuard.Query().Where(g.ID(s.Tenant)).ForUpdate().OnlyID(ctx); err != nil {
		return nil, err
	}
	if err := s.currentBinding(ctx, tx); err != nil {
		return nil, err
	}
	// 同键全版按固定顺序锁定，新号与尚不存在的引用由外层企业行串行化。
	rows, err := tx.HcmPerPolicy.Query().Where(p.TenantID(s.Tenant), p.Kind(key.kind), p.PolicyKey(key.key)).
		Order(ent.Asc(p.FieldRevisionNo, p.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	x := &policyDesk{PolicySession: s, ctx: ctx, tx: tx, rows: rows, key: key}
	return x, x.chain()
}

// currentBinding 旧身份即使自然人相同也不能沿用失效绑定。
func (s PolicySession) currentBinding(ctx context.Context, tx *ent.Tx) error {
	ok, err := tx.HcmPersonBinding.Query().Where(b.ID(s.Binding), b.UserID(s.User), b.EndedAtIsNil(), b.BoundAtLTE(s.Now)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrForbidden
	}
	return nil
}

// chain 逐项核对已锁定的历史，拒绝缺口、逆序、多待核和多末版。
func (x *policyDesk) chain() error {
	for _, v := range x.rows {
		switch v.State {
		case "REQUESTED":
			if x.next != nil {
				return roles.ErrConflict
			}
			x.next = v
		case "LEGACY", "CONFIRMED":
			// 新旧格式一起参加排他，引用资格另验。
			if err := x.nextPeriod(v); err != nil {
				return err
			}
		case "VOIDED", "DECLINED":
		default:
			return roles.ErrConflict
		}
	}
	return nil
}

// nextPeriod 检查有效链的相邻区间后才移动到下一个有效版本。
func (x *policyDesk) nextPeriod(v *ent.HcmPerPolicy) error {
	if x.prior != nil && (x.prior.ValidUntil == nil || !x.prior.ValidUntil.Equal(v.ValidFrom)) {
		return roles.ErrConflict
	}
	x.prior = v
	return nil
}

// Draft 只接受待核稿，版号不得因前件被拒而复用。
func (s PolicySession) Draft(ctx context.Context, tx *ent.Tx, d PolicyDraft) (*ent.HcmPerPolicy, error) {
	x, err := s.lock(ctx, tx, policyScope{s.Tenant, d.Kind, d.Key})
	if err != nil {
		return nil, err
	}
	if x.next != nil || d.Revision < 1 || len(x.rows) > 0 && x.rows[len(x.rows)-1].RevisionNo >= d.Revision {
		return nil, roles.ErrConflict
	}
	// 原始期间和批准引用须完整且可重读。
	if _, _, err = per.BusinessDates(orgfacts.Period{From: d.From, Until: d.Until}, true); err != nil || !keys(d.Proof) {
		return nil, roles.ErrInvalid
	}
	from, err := time.Parse(time.DateOnly, d.From)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	create := tx.HcmPerPolicy.Create().SetTenantID(s.Tenant).SetKind(d.Kind).SetPolicyKey(d.Key).
		SetRevisionNo(d.Revision).SetValidFrom(from).SetApprovalRef(d.Proof).SetState("REQUESTED").SetMakerBindingID(s.Binding)
	return x.saveDraft(create, d, from)
}

// saveDraft 先按子类和范围验明内容，再保存规范化摘要。
func (x *policyDesk) saveDraft(create *ent.HcmPerPolicyCreate, d PolicyDraft, from time.Time) (*ent.HcmPerPolicy, error) {
	if d.Until != "" {
		until, err := time.Parse(time.DateOnly, d.Until)
		if err != nil {
			return nil, roles.ErrInvalid
		}
		create.SetValidUntil(until)
	}
	// 先核验企业、账套和业务日。
	if _, err := x.checkedPolicy(per.ConfigLoad, d.Spec, from); err != nil {
		return nil, err
	}
	// JSONB 换序、空白和数字按原政策查询同一口径处理。
	body, err := normalizedSpec(d.Spec)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	return create.SetSpec(body).SetDigest(digest(body)).Save(x.ctx)
}

// Decide 依据和身份只从原件取得，拒绝路径绝不触碰前版或计数器。
func (s PolicySession) Decide(ctx context.Context, tx *ent.Tx, d PolicyDecision) (*ent.HcmPerPolicy, error) {
	x, err := s.lock(ctx, tx, policyScope{s.Tenant, d.Kind, d.Key})
	if err != nil {
		return nil, err
	}
	if err = x.review(d); err != nil {
		return nil, err
	}
	// 在改动前再次核对范围与生效依据。
	spec, err := x.checkedPolicy(per.ConfigConfirm, x.next.Spec, x.next.ValidFrom)
	if err != nil {
		return nil, err
	}
	if d.Decline {
		return x.decision("DECLINED")
	}
	return x.publish(d, spec)
}

// checkedPolicy 对起草和最终决定应用同一套范围检查。
func (x *policyDesk) checkedPolicy(action string, raw []byte, from time.Time) (policySpec, error) {
	spec, err := parsePolicy(x.key.kind, raw)
	if err != nil {
		return policySpec{}, err
	}
	if err = x.principals(action); err != nil {
		return policySpec{}, err
	}
	grant := PolicyGrant{Actor: x.actor, Maker: x.maker, Tenant: x.Tenant, Book: x.Book, User: x.User, Binding: x.Binding, Kind: x.key.kind, Key: x.key.key,
		Action: action, Subtype: spec.Subtype, Company: spec.Company, Books: slices.Clone(spec.Books), Units: slices.Clone(spec.Units)}
	if x.Permit == nil || !x.Permit(x.ctx, x.tx, grant) {
		return policySpec{}, roles.ErrForbidden
	}
	// 准备与核对均取该事务内的实际依赖。
	return spec, (policyContext{x.ctx, x.tx.Client(), x.Tenant, x.Book}).scope(spec.policyArea, from)
}

// review 同时核对冻结依据与独立身份，不能因旧账号换绑就视为另一个人。
func (x *policyDesk) review(d PolicyDecision) error {
	n := x.next
	if n == nil || n.ID != d.ID || n.RevisionNo != d.Revision || n.Version != d.Version || n.Digest != d.Digest || n.MakerBindingID == nil {
		return roles.ErrConflict
	}
	if d.Void && d.Decline {
		return roles.ErrInvalid
	}
	body, err := normalizedSpec(n.Spec)
	if err != nil || digest(body) != d.Digest || !keys(n.ApprovalRef) {
		return roles.ErrConflict
	}
	return nil
}

// decision 限原待核版本更新一次，后续发布失败由外层整笔回滚。
func (x *policyDesk) decision(state string) (*ent.HcmPerPolicy, error) {
	return x.tx.HcmPerPolicy.UpdateOne(x.next).Where(p.State("REQUESTED"), p.Version(x.next.Version)).
		SetCheckerBindingID(x.Binding).SetDecisionAt(x.Now).SetState(state).AddVersion(1).Save(x.ctx)
}
