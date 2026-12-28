// 仅供已核验平台身份的服务端配置命令调用，原回执和写入共用人事主库事务。
package directory

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// PolicyCommand 准备和核对分属两个操作，不接受操作者、企业或当前授权的外部声明。
type PolicyCommand struct {
	Request  string                   // 幂等请求号
	Draft    *perstore.PolicyDraft    // 仅准备时提供完整规则
	Decision *perstore.PolicyDecision // 仅决定时提供原件引用
}

// PolicyReceipt 仅返回受理原号和当时的非敏感人员配置提醒，回查仍须核当前资格。
type PolicyReceipt struct {
	ID       int64           // 原政策号
	Warnings []PolicyWarning // 配置提醒，缺省无提醒。
}

// action 准备人不得借同一份请求同时通过核对。
func (q PolicyCommand) action() (string, error) {
	if !validKey(q.Request) || (q.Draft == nil) == (q.Decision == nil) {
		return "", roles.ErrInvalid
	}
	if q.Draft != nil {
		return "PER_CONFIG_LOAD", nil
	}
	if q.Decision.Decline {
		return "PER_CONFIG_DECLINE", nil
	}
	return "PER_CONFIG_CONFIRM", nil
}

// ConfigurePolicy 企业与账号按平台顺序锁定。缺失授权、提交未知或回执不符时不返回未提交结果。
func (s SelfAccess) ConfigurePolicy(ctx context.Context, q PolicyCommand) (*PolicyReceipt, error) {
	act, err := q.action()
	if err != nil {
		return nil, err
	}
	if s.Store == nil {
		return nil, roles.ErrForbidden
	}
	// 提交未知时只允许在主库回读原命令。
	return personnelWork(ctx, s, personnelCommand, func(x *workSession) (*PolicyReceipt, error) {
		office, err := x.policySession(s)
		if err != nil {
			return nil, err
		}
		return x.acceptPolicy(office, q, act)
	})
}

// policySession 锁内重取真实账号、绑定、授权、当前成员和实际团队，不继承管理员身份。
func (x *workSession) policySession(s SelfAccess) (perstore.PolicySession, error) {
	office, _, err := x.policyState(s)
	return office, err
}

// policyState 同时返回授权会话与目录快照，供配置查看和备齐检查复用。
func (x *workSession) policyState(s SelfAccess) (perstore.PolicySession, personnelRead, error) {
	var office perstore.PolicySession
	r, err := s.personnelSnapshot(x.ctx, x.Tx.Client(), x.Now)
	if err != nil {
		return office, r, err
	}
	if err = x.loadPolicyTeam(); err != nil {
		return office, r, err
	}
	office, err = x.policyPrincipal(r)
	return office, r, err
}

// loadPolicyTeam 按当前账套重新装配实际团队，供配置权限与候选统计使用。
func (x *workSession) loadPolicyTeam() error {
	a := x.Actor
	k := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, BookID: a.BookID, Choice: a.Choice, At: x.Now}
	var err error
	x.team, err = scopeproof.TeamAt(x.ctx, x.Tx.Client(), k)
	return err
}

// policyPrincipal 会话主库判断和团队路由必须指向同一身份。
func (x *workSession) policyPrincipal(r personnelRead) (perstore.PolicySession, error) {
	a := x.Actor
	var office perstore.PolicySession
	x.me = x.team.Members[a.MembershipID]
	if x.me == nil || x.me.UserID != a.UserID || x.me.Person != r.q.Actor {
		return office, roles.ErrForbidden
	}
	office = perstore.PolicySession{Tenant: r.q.Tenant, Book: r.q.Book, User: int64(a.UserID), Binding: x.me.BindingID, Now: x.Now,
		Impact: PolicyDependencies(x.ctx, x.Tx, r.q.Tenant), Permit: r.policyPermission}
	return office, nil
}

// policyPermission 只由当前锁内会话构造，角色上限、个人范围和适用拒绝均已在同一事务重查。
func (r personnelRead) policyPermission(_ context.Context, _ *ent.Tx, g perstore.PolicyGrant) bool {
	return r.canConfigure(g)
}

// acceptPolicy 先重查当前资格再查受理。原命令未知时只能回查，不重投。
func (x *workSession) acceptPolicy(s perstore.PolicySession, q PolicyCommand, act string) (*PolicyReceipt, error) {
	req, err := x.policyRequest(s, q, act)
	if err != nil {
		return nil, err
	}
	old, err := x.prior(req)
	if err != nil {
		return nil, err
	}
	// 受理回执不附带当前版本全文。
	if old != nil {
		return x.policyReplay(old)
	}
	// 无受理记录且允许执行才进入写路径。
	return x.writePolicy(s, q, req)
}

// policyRequest 摘要包含原件及版本引用。办理人键含平台账号、成员和当前绑定。
func (x *workSession) policyRequest(s perstore.PolicySession, q PolicyCommand, act string) (flow.Request, error) {
	var kind, key string
	var err error
	if q.Draft != nil {
		kind, key = q.Draft.Kind, q.Draft.Key
		err = s.CheckDraft(x.ctx, x.Tx, *q.Draft)
	} else {
		kind, key = q.Decision.Kind, q.Decision.Key
		err = s.CheckDecision(x.ctx, x.Tx, *q.Decision)
	}
	// 不将上传内容或业务明文字段写入对象标识。
	return flow.Request{TenantID: x.Actor.TenantID, BookID: s.Book, ActorKey: x.personnelActor(s.Binding), ActionCode: act,
		ObjectKey: "policy:" + orgDigest(kind, key)[:48], RequestKey: q.Request, Digest: orgDigest(q)}, err
}

// writePolicy 核准事实、映射、受理和事件均在本次事务提交，任何一步出错都不交付回执。
func (x *workSession) writePolicy(s perstore.PolicySession, q PolicyCommand, req flow.Request) (*PolicyReceipt, error) {
	out := &PolicyReceipt{}
	s.Qualify = x.policyQualification(out)
	v, err := x.savePolicy(s, q)
	if err != nil {
		return nil, err
	}
	// 只把原号、版本、受理摘要和非敏感提示纳入审计。
	cmd, err := x.record(req, fmt.Sprint(v.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = x.staffPublication(v, cmd, q.Decision); err != nil {
		return nil, err
	}
	out.ID = v.ID
	_, err = x.log(cmd, req.ObjectKey, workLog{After: v.Version, ReasonDigest: v.Digest, Receipt: out.Warnings})
	return out, err
}

// savePolicy 只在同一授权快照中选择准备或核准。
func (x *workSession) savePolicy(s perstore.PolicySession, q PolicyCommand) (*ent.HcmPerPolicy, error) {
	if q.Draft != nil {
		return s.Draft(x.ctx, x.Tx, *q.Draft)
	}
	return s.Decide(x.ctx, x.Tx, *q.Decision)
}

// staffPublication 准备和拒绝均不触发正式号段，重放在原受理命令处已返回。
func (x *workSession) staffPublication(v *ent.HcmPerPolicy, cmd *ent.HcmCommand, d *perstore.PolicyDecision) error {
	if d == nil || v.Kind != "NUMBER" || v.State != "CONFIRMED" {
		return nil
	}
	q := data.StaffPublication{Policy: v, Command: cmd, Member: int64(x.me.MembershipID), Previous: d.Previous}
	return numberError(q.Link(x.ctx, x.Tx))
}
