// 企业排他锁内先验权再查受理结果，命令和审计与业务变更同事务提交。
package directory

import (
	"errors"
	"fmt"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// runEntry 所有写动作由后端生成独立请求域。
func (e *entrySession) runEntry(action string) (*api.PersonnelDraftReply, error) {
	if action == "READ" || action == "PREVIEW" {
		return e.readEntry(e.input.RevisionId, action)
	}
	if !validKey(e.input.RequestId) {
		return nil, roles.ErrInvalid
	}
	req := e.entryRequest(action)
	return e.acceptEntry(action, req)
}

// acceptEntry 只在已有记录与规范化请求完全一致时返回原单。
func (e *entrySession) acceptEntry(action string, req flow.Request) (*api.PersonnelDraftReply, error) {
	saved, err := e.prior(req)
	if errors.Is(err, flow.ErrConflict) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	// 只在当前权限和原单绑定均未失效时允许重放。
	if saved != nil {
		return e.readEntry(saved.ResultRef, "REPLAY")
	}
	out, err := e.writeEntry(action)
	if err != nil {
		return nil, err
	}
	return out, e.recordEntry(req, out)
}

// entryRequest 用当前账号、成员及人员绑定构造稳定主体键。
func (e *entrySession) entryRequest(action string) flow.Request {
	a, q := e.Actor, e.input
	key := fmt.Sprintf("u:%d:m:%d:b:%d", a.UserID, a.MembershipID, e.owner.BindingID)
	obj := "revision:" + q.RevisionId
	if action == "CREATE" {
		obj = "source:" + orgDigest(q.SourceKey, q.ObjectId)
	}
	return flow.Request{TenantID: a.TenantID, BookID: a.BookID, ActorKey: key, ActionCode: "PER_DRAFT_" + action,
		RequestKey: q.RequestId, ObjectKey: obj, Digest: orgDigest(q, e.digest, e.materialProof())}
}

// recordEntry 审计只记原单版本与非敏感回执。
func (e *entrySession) recordEntry(req flow.Request, out *api.PersonnelDraftReply) error {
	cmd, err := e.record(req, out.RevisionId, "COMPLETED")
	if err != nil {
		return err
	}
	// 审计按实际修订版本记载变更前后值。
	rev, err := strconv.ParseInt(out.RevisionNo, 10, 32)
	if err != nil {
		return err
	}
	v, err := strconv.ParseInt(out.Version, 10, 64)
	if err != nil {
		return err
	}
	_, err = e.log(cmd, "revision:"+out.RevisionId, workLog{Revision: int32(rev), Before: v - 1, After: v, Receipt: out.State})
	return err
}
