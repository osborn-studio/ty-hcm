// 逐项改派沿用接手候选的锁与身份核验，不改变整单经办人及其他事项。
package directory

import (
	"context"
	"math"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReassignFollowup 只有有权经办才能发起指派，候选身份与许可均从锁内取。
func (w Workflow) ReassignFollowup(ctx context.Context, in *api.PersonnelFollowupReassign) (*api.PersonnelFollowupReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), edition: in.GetExpectedEdition(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.edition == "" || v.version == "" || !canonicalRecord(in.GetOwnerMemberId()) || mustRecordID(in.GetOwnerMemberId()) > math.MaxUint32 || !perstore.FollowupRef(in.GetProofRef()) {
		return nil, ErrInvalid
	}
	scope := &data.PERApprovalScope{Case: v.caseNo(), Takeover: uint32(mustRecordID(in.GetOwnerMemberId()))}
	var out *api.PersonnelFollowupReceipt
	// 同一企业锁内区分有权指派的经办人和接收方。
	err = w.runPERScope(ctx, scope, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.reassign(v, in)
		return err
	})
	return out, err
}

// reassign 改派与新责任人办理使用相同的门店及字段写权限。
func (v *followupWork) reassign(in followupInput, msg *api.PersonnelFollowupReassign) (*api.PersonnelFollowupReceipt, error) {
	next, err := v.followupCandidate(msg)
	if err != nil {
		return nil, err
	}
	// 绑定变化后不能静默把旧请求转给另一自然人。
	req := v.request("PER_FOLLOWUP_REASSIGN", in.request, in.edition, in.version, next, msg.GetProofRef())
	cmd, old, err := v.begin(req)
	if err != nil || old != nil {
		return v.replayed(old, err)
	}
	if v.row.Version != in.versionNo() || v.row.Edition != in.editionNo() {
		return nil, ErrConflict
	}
	return v.saveAssignment(cmd, next, msg.GetProofRef())
}

// saveAssignment 指派证据、并发版本和经办事件必须同时成功。
func (v *followupWork) saveAssignment(cmd *ent.HcmCommand, next data.FollowupOwner, proof string) (*api.PersonnelFollowupReceipt, error) {
	v.actor.Command = cmd.ID
	change := data.FollowupAssignment{Actor: v.actor, Previous: v.owner, Next: next, Proof: proof, At: v.t.Now}
	row, err := change.Save(v.x.ctx, v.x.Tx, v.row)
	if err != nil {
		return nil, entryEditError(err)
	}
	if err = v.finishCommand(cmd, row, v.row.Version, cmd.ActionCode); err != nil {
		return nil, err
	}
	return v.receipt(row)
}

// followupCandidate 仅以候选成员的当前绑定重算交接办理权，并按归并根回避指派人。
func (v *followupWork) followupCandidate(msg *api.PersonnelFollowupReassign) (data.FollowupOwner, error) {
	candidate := *v.x
	candidate.me = v.x.team.Members[uint32(mustRecordID(msg.GetOwnerMemberId()))]
	if !followupPermit(&candidate, v.t, v.d, true) {
		return data.FollowupOwner{}, roles.ErrForbidden
	}
	// 旧别名和保留根是同一自然人，不能借双账号自行认领。
	return v.checkedCandidate(candidate)
}

// checkedCandidate 改派列表与实际办理均按归并后的自然人回避。
func (v *followupWork) checkedCandidate(candidate workSession) (data.FollowupOwner, error) {
	actorRoot := perstore.PolicyPerson(v.x.me.Person, v.aliases)
	candidateRoot := perstore.PolicyPerson(candidate.me.Person, v.aliases)
	if actorRoot == "" || candidateRoot == "" || actorRoot == candidateRoot {
		return data.FollowupOwner{}, roles.ErrForbidden
	}
	return data.FollowupOwner{Member: int64(candidate.me.MembershipID), Binding: candidate.me.BindingID, Key: candidate.me.Person}, nil
}
