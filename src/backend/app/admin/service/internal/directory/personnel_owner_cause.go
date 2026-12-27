// 接手、批准后到岗和后续改期共用原经办资格检查。任何客户端事由都不作为豁免依据。
package directory

import (
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// handlerCause 当前有效的完整授权可以继续办理。失效时先找离职或停用的正面证据，再判换绑或失范围。
func (t *approvalTicket) handlerCause(a flow.Actor, b *ent.HcmPersonBinding) (string, error) {
	m := t.team.Members[a.MemberID]
	if b.ID != a.BindingID || b.PersonKey != a.PersonKey || b.EvidenceRef == "" || b.BoundAt.After(t.Now) {
		return "", ErrConflict
	}
	bound := m != nil && workActor(m) == a
	if bound && t.permit(m, "entry", "submit", "DRAFT") {
		return "", nil
	}
	cause, err := t.handlerStop(a, b)
	if err != nil || cause != "" {
		return cause, err
	}
	// 未知身份不能当作已停用。
	if b.EndedAt != nil && !b.EndedAt.After(t.Now) || m != nil && !bound {
		return "REBOUND", nil
	}
	if bound {
		return "SCOPE_LOST", nil
	}
	return "", nil
}

// bindingEndProof 账号服务只结束原段并增加版本，新绑定另建编号。缺席、撤权和口头说明均不是终结凭据。
func (t *approvalTicket) bindingEndProof(cause string, b *ent.HcmPersonBinding) string {
	if cause != "REBOUND" {
		return ""
	}
	return t.endedBinding(b)
}

// endedBinding 仅原账号正式结束、有出处且已换版的同一绑定段可作永久失权依据。
func (t *approvalTicket) endedBinding(b *ent.HcmPersonBinding) string {
	if b.EndedAt == nil || b.EndedAt.After(t.Now) || !b.EndedAt.After(b.BoundAt) {
		return ""
	}
	// handlerCause 已按原成员、所属企业、账号和人员核对绑定。签名再绑定本段凭据和版本。
	if b.Version <= 1 || !orgText(b.EvidenceRef) {
		return ""
	}
	return orgDigest(b.ID, b.UserID, b.PersonKey, b.Version, b.BoundAt, b.EndedAt, b.EvidenceRef)
}

// handlerStop 沿原绑定验证同企业原成员和账号。团队名单会过滤临时锁定等情况，缺席不足以证明停用。
func (t *approvalTicket) handlerStop(a flow.Actor, b *ent.HcmPersonBinding) (string, error) {
	if b.UserID <= 0 || b.UserID > math.MaxUint32 {
		return "", ErrConflict
	}
	u := uint32(b.UserID)
	m, err := t.Tx.Membership.Query().Where(membership.ID(a.MemberID), membership.TenantID(t.Actor.TenantID),
		membership.UserID(u), membership.DeletedAtIsNil()).Select(membership.FieldStatus).Only(t.ctx)
	if err != nil {
		return "", err
	}
	account, err := t.Tx.User.Query().Where(user.ID(u), user.TenantID(t.Actor.TenantID), user.DeletedAtIsNil()).Select(user.FieldStatus).Only(t.ctx)
	if err != nil {
		return "", err
	}
	// 仅明确的停用状态可单独证明原人已停用。
	if valueOf(account.Status) == user.StatusDisabled || valueOf(m.Status) == membership.StatusDisabled {
		return "DISABLED", nil
	}
	return t.handlerExit(a.PersonKey)
}

// handlerExit 用企业内归并前后的所有人员号核对雇佣，不能因一份旧雇佣已结束而忽略仍在职的关系。
func (t *approvalTicket) handlerExit(key string) (string, error) {
	root := perstore.PolicyPerson(key, t.aliases)
	if root == "" {
		return "", ErrConflict
	}
	keys := t.handlerKeys(root)
	tenant := int64(t.Actor.TenantID)
	ids, err := t.Tx.HcmPerPerson.Query().Where(person.TenantID(tenant), person.PersonKeyIn(keys...)).IDs(t.ctx)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	// 存在另一份当前雇佣时，已关闭的历史段不能证明离职。
	rows, err := t.Tx.HcmPerEmployment.Query().Where(job.TenantID(tenant), job.PersonIDIn(ids...)).
		Select(job.FieldValidFrom, job.FieldValidUntil, job.FieldExitRef).All(t.ctx)
	if err != nil {
		return "", err
	}
	return t.effectiveExit(rows)
}

// effectiveExit 按账套当地日核对离职原单，早于本次办理的历史离职和未来的清退都不能放行。
func (t *approvalTicket) effectiveExit(rows []*ent.HcmPerEmployment) (string, error) {
	loc, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return "", err
	}
	day := t.Now.In(loc).Format(time.DateOnly)
	start := t.row.CreatedAt.In(loc).Format(time.DateOnly)
	cause := ""
	for _, r := range rows {
		if r.ValidFrom.Format(time.DateOnly) > day {
			continue
		}
		// 止日为第一个不再在职的日期，到止日当天才可采用离职原单。
		if r.ValidUntil == nil || r.ValidUntil.Format(time.DateOnly) > day {
			return "", nil
		}
		if r.ValidUntil.Format(time.DateOnly) >= start && orgText(valueOf(r.ExitRef)) {
			cause = "LEFT"
		}
	}
	return cause, nil
}

// handlerKeys 取同一保留人名下全部历史人员键，不接受不同人员的离职原件。
func (t *approvalTicket) handlerKeys(root string) []string {
	keys := []string{root}
	for other := range t.aliases {
		if perstore.PolicyPerson(other, t.aliases) == root {
			keys = append(keys, other)
		}
	}
	return keys
}
