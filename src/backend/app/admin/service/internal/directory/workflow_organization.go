package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"google.golang.org/protobuf/proto"
)

// applyOrg 仅使用冻结申请和核准处理人调用 Holo 原生组织保存，不授予登录账号后台管理权。
func (t *ticket) applyOrg(e flow.Execution) error {
	a := proto.CloneOf(t.Form.Organization)
	a.ApprovalId = e.Identity.InstructionKey
	if t.history.used[a.ApprovalId] || t.Approved.PersonKey == "" || t.Approved.PersonKey == t.Value.Owner.PersonKey {
		return ErrConflict
	}
	x := t.organizationRequest(e, a)
	if structural(a.Action) && a.Action != "MOVE" {
		x.mask = []string{"status"}
	}
	if err := x.plan(t.ctx, a); err != nil {
		return err
	}
	p := orgPermit{Applicant: t.Value.Owner.PersonKey, Approver: t.Approved.PersonKey, Evidence: e.Identity.InputDigest}
	return x.publish(t.ctx, p)
}

// organizationRequest 原审批号、执行效果号与 Holo 变更号一一对应。
func (t *ticket) organizationRequest(e flow.Execution, a *api.OrgApproval) *orgRequest {
	u := t.Actor
	op := Operation{Codes: t.leaderCodes, Workspace: true, TenantID: u.TenantID, BookID: u.BookID, RootID: t.history.root,
		ActorID: u.UserID, ActorMemberID: u.MembershipID, ActorEpoch: u.Epoch}
	q := &api.OrgApplication{ApprovalId: a.ApprovalId, RequestKey: e.Identity.InstructionKey, GuardVersion: t.Guard}
	cmd := command{kind: "org", op: op, digest: e.Identity.InputDigest, input: &identity.DirectoryChange{RequestKey: q.RequestKey}}
	return &orgRequest{revisionID: t.row.ID, mask: t.Form.Fields, orgHistory: t.history, cmd: cmd, input: q, proof: e.Identity.InputDigest, write: true}
}
