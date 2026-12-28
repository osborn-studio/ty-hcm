// 同一企业事务核对实际预约与审批资格。不能根据准备文件自报的参与人名单发布。
package directory

import (
	"context"
	"fmt"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// PolicyDependencies 只使用调用事务。尚无档案的登记、接收店、改期和旧预约均参加核对。
func PolicyDependencies(ctx context.Context, tx *ent.Tx, tenant int64) func(perstore.PolicyImpact) error {
	return func(q perstore.PolicyImpact) error {
		if tx == nil || tenant < 1 || len(q.Units) == 0 || q.From.IsZero() {
			return ErrConflict
		}
		switch q.Subtype {
		case "ENABLE", "POST", "CAPACITY", "LOCK", "PAYROLL", "DUTY":
			// 缺失签发范围不能当成没有与政策相交的办理。
			if q.Company == "" || len(q.Books) == 0 || q.Until != nil && !q.From.Before(*q.Until) {
				return ErrConflict
			}
			x := personnelImpact{tx: tx, tenant: tenant, units: q.Units, position: q.Position, policy: &q}
			// 仅算薪责任与工资组合允许先核准未送审或待补资料的草稿。
			if !x.docketsReady(ctx, q.Subtype == "DUTY" || q.Subtype == "PAYROLL") {
				return ErrConflict
			}
			return x.promises(ctx)
		}
		// 其他政策的原引用按冻结版继续读，不迁移存量草稿。
		return nil
	}
}

// PolicyStepStaffing 记录审批规则某一步当前可办理的自然人数。
type PolicyStepStaffing struct {
	Step     int    `json:"step"`     // 审批步骤号
	Action   string `json:"action"`   // 节点动作
	Eligible int    `json:"eligible"` // 当前合格自然人数
}

// PolicyStaffing 记录按公司计算的逐步候选人数、经办人数和固定提醒。
type PolicyStaffing struct {
	Company   string               `json:"company"`   // 实际业务公司
	Handlers  int                  `json:"handlers"`  // 可发起该表单的自然人数
	Steps     []PolicyStepStaffing `json:"steps"`     // 各步骤合格人数
	Warnings  []PolicyWarning      `json:"warnings"`  // 固定人数与替补提醒
	CanEnable bool                 `json:"canEnable"` // 每步至少一人时可启用
}

// qualifyPolicy 固定门店与审批表单共同决定规则号。同一锁内按真实成员、分配及归并身份复核每一步。
func (x *workSession) qualifyPolicy(q perstore.PolicyRoute) ([]PolicyWarning, bool) {
	s, ok := x.policyStaffing(q)
	return s.Warnings, ok
}

// policyStaffing 复用核准时的团队、表单与授权条件，不另写人数判定。
func (x *workSession) policyStaffing(q perstore.PolicyRoute) (PolicyStaffing, bool) {
	t, ok := x.policyTicket(q)
	if !ok {
		return PolicyStaffing{Company: q.Company, Steps: []PolicyStepStaffing{}}, false
	}
	return t.configStaffing(q)
}

// policyTicket 固定当前实际团队与表单资格，供核准和查看共用。
func (x *workSession) policyTicket(q perstore.PolicyRoute) (*approvalTicket, bool) {
	store := fmt.Sprint(q.Org)
	if x.entryStore(q.Object) != store || personnelRuleKey(q.Form, q.Company, store) != q.Key || len(q.Steps) == 0 {
		return nil, false
	}
	if err := x.loadTree(); err != nil {
		return nil, false
	}
	aliases, err := x.approvalAliases()
	if err != nil {
		return nil, false
	}
	// 当前实际团队已滤掉停用、无权、绑定过期的成员及显式拒绝。
	t := &approvalTicket{ticket: &ticket{workSession: x}, aliases: aliases}
	t.body.Object, t.body.Store = q.Object, store
	t.policyForm(q)
	return t, true
}

// policyForm 与送审共用表单和动作判断，仅设置本次资格核验所需的业务日与表单类型。
func (t *approvalTicket) policyForm(q perstore.PolicyRoute) {
	day := q.From.Format(time.DateOnly)
	t.body.Data = &api.PersonnelDraftData{ArrivalDate: &day}
	// 按正式异动表单构造申请，不能借用入职审批人的权限。
	if axis := map[string]string{"transfer": "TRANSFER", "secondment": "SECONDMENT", "exit": "EXIT", "resolution": "RESOLUTION", "term": "STATUS"}[q.Form]; axis != "" {
		t.body.Term = &perstore.TermProof{Axis: axis}
	}
	// 历史采用仅标识审批用途，核准规则不需要取得历史原件。
	if q.Form == "history" {
		t.body.History = &historyBasis{}
	}
	// 资料更正按独立表单和动作选人，不借用入职或合拆规则。
	if q.Form == "profile" {
		t.body.Profile = &profilePayload{Field: "NAME"}
	}
}

// configStaffing 逐步统计合格自然人，某一步无人时拒绝启用，人数不足只记录提醒。
func (t *approvalTicket) configStaffing(q perstore.PolicyRoute) (PolicyStaffing, bool) {
	out := PolicyStaffing{Company: q.Company, Steps: make([]PolicyStepStaffing, 0, len(q.Steps))}
	managers := t.approvalManagers()
	steps := make([]map[string]bool, len(q.Steps))
	for i, step := range q.Steps {
		steps[i] = t.stepHolders(step, managers)
		out.Steps = append(out.Steps, PolicyStepStaffing{Step: i + 1, Action: step.Action, Eligible: len(steps[i])})
		if len(steps[i]) == 0 {
			return out, false
		}
	}
	return t.staffingTotals(out, steps)
}

// staffingTotals 补齐经办人数、提醒和可启用结论。
func (t *approvalTicket) staffingTotals(out PolicyStaffing, steps []map[string]bool) (PolicyStaffing, bool) {
	handlers, ok := t.policyHandlers()
	if !ok {
		return out, false
	}
	out.Handlers = len(handlers)
	out.Warnings = staffingWarnings(handlers, steps)
	out.CanEnable = true
	return out, true
}

// stepHolders 每一步都要有真实处理人，按自然人去重。
func (t *approvalTicket) stepHolders(step flow.Node, managers []string) map[string]bool {
	seen := map[string]bool{}
	for _, m := range t.team.Members {
		if !t.qualifiedHolder(step, m, managers) {
			continue
		}
		// 当前账号沿核准归并链计数。
		key := perstore.PolicyPerson(m.Person, t.aliases)
		if key == "" {
			return nil
		}
		seen[key] = true
	}
	return seen
}

// qualifiedHolder 核准时尚无目标店，至少要有一间不同门店的完整接收授权。办理时再严格匹配本单目标店。
func (t *approvalTicket) qualifiedHolder(n flow.Node, m *scopeproof.Colleague, managers []string) bool {
	q := t.approvalRequest(m, n.Action, n.Code, "PENDING")
	if n.Action != "receive" {
		return assignedConfig(n, m, managers) && policy.QualifiesStep(q, t.storeGrants(m, q, t.body.Store))
	}
	for _, row := range m.Rows {
		if row.Kind != "STORE" || row.Key == "" || row.Key == t.body.Store || t.entryStore(row.ObjectID) != row.Key {
			continue
		}
		// 接收店负责人不能由原店负责人替代。
		if n.Mode == "MANAGER" {
			managers = t.storeManagers(row.Key)
		}
		q.Objects = []string{row.ObjectID}
		if assignedConfig(n, m, managers) && policy.QualifiesStep(q, t.storeGrants(m, q, row.Key)) {
			return true
		}
	}
	return false
}

// assignedConfig 指定人、角色及当前组织负责人只能按各自实际依据入选。
func assignedConfig(n flow.Node, m *scopeproof.Colleague, managers []string) bool {
	switch n.Mode {
	case "PERSON":
		return m.Person == n.PersonKey
	case "ROLE":
		return slices.Contains(m.Roles, n.RoleID)
	case "MANAGER":
		return slices.Contains(managers, m.Person)
	}
	return false
}
