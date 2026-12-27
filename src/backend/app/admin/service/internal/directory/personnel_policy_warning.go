// 核准时仅保存非敏感提示。原命令回查不能按新的人员名单重算。
package directory

import (
	"encoding/json"
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// PolicyWarning 只标识固定提醒类别，步骤号从一开始。整单人数不足不附带步骤。
type PolicyWarning struct {
	Code string `json:"code"`           // 人数不足或本步没有替补。
	Step int    `json:"step,omitempty"` // 审批步骤号。
}

const (
	tooFewPeople = "PER_POLICY_TOO_FEW_PEOPLE" // 不能同时安排经办与独立审批。
	noBackup     = "PER_POLICY_NO_BACKUP"      // 本步只有一位合格自然人。
)

// policyQualification 只在核准规则时计算一次，失败则不签发且不产生任何提示回执。
func (x *workSession) policyQualification(out *PolicyReceipt) func(perstore.PolicyRoute) bool {
	return func(q perstore.PolicyRoute) bool {
		warnings, ok := x.qualifyPolicy(q)
		if !ok {
			return false
		}
		out.Warnings = warnings
		return true
	}
}

// policyHandlers 经办资格与每步审批资格分开计算，与正式送审一样使用当前店的完整授权。
func (t *approvalTicket) policyHandlers() (map[string]bool, bool) {
	handlers := map[string]bool{}
	for _, m := range t.team.Members {
		if !t.canStartPolicy(m) {
			continue
		}
		key := perstore.PolicyPerson(m.Person, t.aliases)
		if key == "" {
			return nil, false
		}
		handlers[key] = true
	}
	return handlers, true
}

// canStartPolicy 普通属性共用一份规则，能独立办理任一属性的成员都算该表单的经办人。
func (t approvalTicket) canStartPolicy(m *scopeproof.Colleague) bool {
	if t.body.form() != "term" {
		return t.permit(m, "entry", "submit", "DRAFT")
	}
	for _, axis := range []string{"STATUS", "GRADE", "PAY_BASIS", "RELATION"} {
		t.body.Term = &perstore.TermProof{Axis: axis}
		if t.permit(m, "entry", "submit", "DRAFT") {
			return true
		}
	}
	return false
}

// staffingWarnings 至少一位经办人与每步的审批人可以相互独立。接收人有权时也可审批。
func staffingWarnings(handlers map[string]bool, steps []map[string]bool) []PolicyWarning {
	var warnings []PolicyWarning
	// 某步唯一候选人不能作为本单经办，换账号也不例外。
	independent := false
	for key := range handlers {
		if !slices.ContainsFunc(steps, func(step map[string]bool) bool { return len(step) == 1 && step[key] }) {
			independent = true
			break
		}
	}
	if !independent {
		warnings = append(warnings, PolicyWarning{Code: tooFewPeople})
	}
	// 先列整体提醒，其后严格按步骤顺序输出。
	for i, step := range steps {
		if len(step) == 1 {
			warnings = append(warnings, PolicyWarning{Code: noBackup, Step: i + 1})
		}
	}
	return warnings
}

// policyReplay 查询同企业同账套、原配置命令的唯一事件，旧事件无提示时仅回原号。
func (x *workSession) policyReplay(cmd *ent.HcmCommand) (*PolicyReceipt, error) {
	id, err := strconv.ParseInt(cmd.ResultRef, 10, 64)
	if err != nil || id < 1 || valueOf(cmd.BookID) != x.Actor.BookID {
		return nil, roles.ErrConflict
	}
	// 取回原命令同主体的唯一事件，不接受当前人员计算结果代替。
	log, err := x.Tx.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID), hcmevent.TenantID(cmd.TenantID),
		hcmevent.BookID(x.Actor.BookID), hcmevent.EventCode(cmd.ActionCode), hcmevent.ActorKey(cmd.ActorKey)).
		Select(hcmevent.FieldDetails).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	var details struct {
		Receipt []PolicyWarning // 事件中保存的固定提示。
	}
	// 新提醒须有固定编码和严格递增的步骤号。
	if json.Unmarshal(log.Details, &details) != nil || !validWarnings(details.Receipt) {
		return nil, roles.ErrConflict
	}
	return &PolicyReceipt{ID: id, Warnings: details.Receipt}, nil
}

// validWarnings 仅接受核准时允许的固定编码和递增步骤，异常事件不当作没有提示。
func validWarnings(warnings []PolicyWarning) bool {
	last := 0
	for i, warning := range warnings {
		if i == 0 && warning.Code == tooFewPeople && warning.Step == 0 {
			continue
		}
		if warning.Code != noBackup || warning.Step <= last {
			return false
		}
		last = warning.Step
	}
	return true
}
