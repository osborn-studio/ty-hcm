// 主岗接收和最终审批只核实际节点顺序及原人绑定，不创建审批流程。
package directory

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MoveStep 服务端按完成顺序读取，保留批准时的实际身份并重核原节点。
type MoveStep struct {
	Case, Revision int64           // 原单修订
	Company, Store string          // 接收范围
	Actor          flow.Actor      // 该步原实办
	Node           flow.Resolution // 当前完整授权、委托和原绑定
}

// MoveRoute 只有跨店需要两步，同人兼有两项资格仍需两次独立完成。
type MoveRoute struct {
	Handler flow.Actor // 原提交人
	Steps   []MoveStep // 不重新排序
}

// check 按原单、接收公司和门店核实际步骤，不能补造或交换先后。
func (r MoveRoute) check(ref MoveRef, from, to MovePost) error {
	if r.Handler.MemberID == 0 || r.Handler.BindingID <= 0 || !moveKeys(r.Handler.PersonKey) || r.Handler.PersonKey == ref.Subject {
		return roles.ErrForbidden
	}
	required := moveSteps(from, to)
	if len(r.Steps) != len(required) {
		return roles.ErrConflict
	}
	// 原单、原人和实际动作都须一致。
	for i, s := range r.Steps {
		if s.Case != ref.Case || s.Revision != ref.Revision || s.Company != to.Company || s.Store != to.Store || s.Node.NodeCode != required[i] {
			return roles.ErrConflict
		}
		if !s.allowed(ref, r.Handler) {
			return roles.ErrForbidden
		}
	}
	return nil
}

// moveSteps 门店范围按雇主和门店共同定位。
func moveSteps(from, to MovePost) []string {
	if from.Store != to.Store || from.Company != to.Company {
		return []string{"RECEIVE", "APPROVE"}
	}
	return []string{"APPROVE"}
}

// allowed 接收仅核本店，审批核完整范围。两步均复用流程的自然人回避。
func (s MoveStep) allowed(ref MoveRef, handler flow.Actor) bool {
	n := s.Node
	if int64(n.TenantID) != ref.Tenant || n.SubmitterKey != handler.PersonKey || len(n.Candidates) != 1 {
		return false
	}
	if n.NodeCode == "RECEIVE" && n.ScopeKey != s.Store {
		return false
	}
	if n.Candidates[0].Principal.PersonKey == ref.Subject || s.Actor.PersonKey == ref.Subject {
		return false
	}
	actual, err := flow.Resolve(n)
	return err == nil && actual == s.Actor
}

// salary 同单含金额时也须是本单的提交人和最终审批人，不得以接收人代替。
func (r MoveRoute) salary(s SalaryReview) bool {
	final := r.Steps[len(r.Steps)-1]
	return r.Handler == s.Handler && final.Actor == s.Approver && final.Node.Candidates[0].Principal == s.Principal
}
