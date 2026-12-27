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
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// PolicyDependencies 只使用调用事务。尚无档案的登记、接收店、改期和旧预约均参加核对。
func PolicyDependencies(ctx context.Context, tx *ent.Tx, tenant int64) func(perstore.PolicyImpact) error {
	return func(q perstore.PolicyImpact) error {
		if tx == nil || tenant < 1 || len(q.Units) == 0 || q.From.IsZero() {
			return ErrConflict
		}
		switch q.Subtype {
		case "ENABLE", "POST", "CAPACITY", "LOCK", "PAYROLL":
			x := personnelImpact{tx: tx, tenant: tenant, units: q.Units, position: q.Position}
			if !x.docketsClear(ctx) {
				return ErrConflict
			}
			return x.promises(ctx)
		}
		// 其他政策的原引用按冻结版继续读，不迁移存量草稿。
		return nil
	}
}

// qualifyPolicy 固定门店与审批表单共同决定规则号。同一锁内按真实成员、分配及归并身份复核每一步。
func (x *workSession) qualifyPolicy(q perstore.PolicyRoute) bool {
	store := fmt.Sprint(q.Org)
	if x.entryStore(q.Object) != store || personnelRuleKey(q.Form, q.Company, store) != q.Key || len(q.Steps) == 0 {
		return false
	}
	if err := x.loadTree(); err != nil {
		return false
	}
	aliases, err := x.approvalAliases()
	if err != nil {
		return false
	}
	// 当前实际团队已滤掉停用、无权、绑定过期的成员及显式拒绝。
	t := approvalTicket{ticket: &ticket{workSession: x}, aliases: aliases}
	t.body.Object, t.body.Store = q.Object, store
	day := q.From.Format(time.DateOnly)
	t.body.Data = &api.PersonnelDraftData{ArrivalDate: &day}
	return t.configSteps(q)
}

// configSteps 逐步核资格。入职至少要有三个独立自然人，不能靠同一人的多个账号补足。
func (t *approvalTicket) configSteps(q perstore.PolicyRoute) bool {
	managers := t.approvalManagers()
	seen := map[string]bool{}
	for _, step := range q.Steps {
		if !t.stepHolders(step, managers, seen) {
			return false
		}
	}
	return q.Form != "entry" || len(seen) >= 3
}

// stepHolders 每一步都要有真实处理人，按自然人去重。
func (t *approvalTicket) stepHolders(step flow.Node, managers []string, seen map[string]bool) bool {
	n := 0
	for _, m := range t.team.Members {
		if !assignedConfig(step, m, managers) || !t.permit(m, step.Action, step.Code, "PENDING") {
			continue
		}
		// 当前账号沿核准归并链计数。
		key := perstore.PolicyPerson(m.Person, t.aliases)
		if key == "" {
			return false
		}
		seen[key] = true
		n++
	}
	return n > 0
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
