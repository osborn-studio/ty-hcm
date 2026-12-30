// 业务申请与外部核准入口共用组织版本事务，办理依据各自独立。
package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// Intent 入口固定组织管理员、企业、账套和预览内容。
func (u UserEditor) Intent(ctx context.Context, in *api.OrgIntent, write bool) (*api.OrgDecision, *identity.DirectoryReceipt, error) {
	if in.GetChange() == nil || in.Change.ApprovalId != "" || !validKey(in.RequestKey) || in.GuardVersion <= 0 {
		return nil, nil, ErrInvalid
	}
	if err := u.Store.syncTree(ctx, u.Actor.TenantID, u.Actor.RequireShared); err != nil {
		return nil, nil, err
	}
	// 组织快照已同步，再用同一账号核权并试算。
	x := u.newIntent(in, write)
	err := u.Access.WithAccounts(ctx, u.Actor, roles.AccountOperation{Write: true, Run: x.execute})
	if !write && errors.Is(err, errOrgTrial) {
		err = nil
		if x.decision.Route == "DIRECT" {
			err = u.Access.ReviewOrg(u.Actor, x.proof, false)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	return x.decision, x.receipt, nil
}

// projectIntent 先核验拟提交字段，再执行与真实提交一致的验证。
func (x *orgRequest) projectIntent(ctx context.Context) error {
	a := proto.CloneOf(x.intent.Change)
	if a.EffectiveOn < x.today || !orgText(a.Reason) || len(x.rows) == 0 {
		return ErrInvalid
	}
	if err := x.resolveIntent(a); err != nil {
		// 结构校验已因在办事项或同日限制中止时，仍可给出获权的业务摘要。
		return x.explainImpact(ctx, a, err)
	}
	p, ok := x.directRule(ctx, a)
	before := orgDigest(x.rows, x.source, x.key, x.cmd.digest)
	if err := x.plan(ctx, a); err != nil {
		return x.explainImpact(ctx, a, err)
	}
	// 只有试算通过才选择直接办理或审批。
	x.decision = &api.OrgDecision{Review: x.review, Route: "APPROVAL", Issue: "需独立审批，缺少有效规则或材料时仅可暂存草稿"}
	if ok {
		x.decision.Route = "DIRECT"
		x.decision.PolicyVersion = p.Version
		x.decision.Issue = ""
	}
	x.proof = orgDigest(before, x.decision)
	return x.acceptPolicy(ctx, p)
}

// newIntent 政策来源按操作账号和请求内容确定，客户端不能指定。
func (u UserEditor) newIntent(in *api.OrgIntent, write bool) *orgRequest {
	digest := orgDigest("org-intent", u.Actor.BookID, u.Actor.UserID, in)
	key := "policy-" + digest[:40]
	q := &api.OrgApplication{ApprovalId: key, RequestKey: in.RequestKey, GuardVersion: in.GuardVersion}
	x := &orgRequest{user: u, input: q, write: write, intent: in}
	x.cmd = command{kind: "org", input: &identity.DirectoryChange{RequestKey: in.RequestKey}, digest: digest}
	x.cmd.op.Workspace = true
	return x
}
