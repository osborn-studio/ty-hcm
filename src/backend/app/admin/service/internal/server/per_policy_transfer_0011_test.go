// 固定两步调动规则经真实目录核对每个步骤的资格、完整授权和覆盖范围。
package server_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferOffice11 角色包含两人，但只有获单独直授者可以担任第一步。
func transferOffice11(t *testing.T) (*approvalEnv, uint32) {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(rows []object) []object {
		rows = ruleCatalog11(rows)
		fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
		p := object{"fields": fields, "states": []string{"PENDING"}, "flow": "review", "node": "review"}
		return append(rows, object{"id": "per.review", "resource": "personnel", "action": "review", "name": "人事复核", "profile": p, "objects": rows[0]["objects"]})
	})
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad))
	perDirect(t, f, a.account, per.ConfigConfirm)
	onboardFixture(t, a)
	a.approvalAgent(t, "review")
	return a, role0015(t, a)
}

// routeConfig11 指派方式由配置人给出，步骤类型和表单需由目录逐项核实。
func (a *approvalEnv) routeConfig11(t *testing.T, form string, steps []object) directory.PolicyCommand {
	t.Helper()
	d := routeDraft11(t, a, object{"mode": "PERSON", "personKey": "m2"})
	var spec object
	ensure(t, json.Unmarshal(d.Draft.Spec, &spec))
	spec["formKey"], spec["steps"] = form, steps
	raw, err := json.Marshal(spec)
	ensure(t, err)
	// 与正式固定规则使用同一法人和门店的稳定键。
	prefix := map[string]string{"transfer": "PER-MOVE-", "secondment": "PER-AUX-", "entry": "PER-", "exit": "PER-EXIT-", "term": "PER-TERM-", "resolution": "PER-RES-", "history": "PER-HISTORY-"}
	d.Draft.Key = prefix[form] + strings.TrimPrefix(d.Draft.Key, "PER-")
	d.Draft.Spec = raw
	return d
}

// routeSteps11 单独指定接收和终审账号，不强制两步必须由不同人办理。
func routeSteps11(receiver string) []object {
	var steps []object
	if receiver != "" {
		steps = append(steps, object{"step": 1, "mode": "PERSON", "personKey": receiver, "qualification": "receive"})
	}
	return append(steps, object{"step": len(steps) + 1, "mode": "PERSON", "personKey": "m2", "qualification": "approve"})
}

// transferDecision11 先准备后只传原号给独立核准人。
func (a *approvalEnv) transferDecision11(t *testing.T, role uint32) directory.PolicyCommand {
	t.Helper()
	steps := routeSteps11("m2")
	if role != 0 {
		steps[0] = object{"step": 1, "mode": "ROLE", "roleId": role, "qualification": "receive"}
	}
	d := a.routeConfig11(t, "transfer", steps)
	r, err := configActor11(t, a.reader).ConfigurePolicy(t.Context(), d)
	ensure(t, err)
	return policyDecision11(t, a, r.ID, 0)
}

// TestPER0011TransferRoster 两个角色成员中只有一个在接收店有确认权，两个步骤都无替补。
func TestPER0011TransferRoster(t *testing.T) {
	a := routeTeam15(t)
	a.routeGrants15(t, "transfer")
	a.approvalAgent(t, "approve")
	q := a.transferDecision11(t, role0015(t, a.approvalEnv))
	r, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, r, `[{"code":"PER_POLICY_NO_BACKUP","step":1},{"code":"PER_POLICY_NO_BACKUP","step":2}]`)
}

// denyTransfer11 无合格人时拒绝整笔核准，不允许留下命令、事件或审批规则。
func (a *approvalEnv) denyTransfer11(t *testing.T, q directory.PolicyCommand) {
	t.Helper()
	before := a.policyWrites11(t)
	r, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	if r != nil || !errors.Is(err, roles.ErrForbidden) || a.policyWrites11(t) != before {
		t.Fatal("本表单缺人仍被其他动作资格替代", err)
	}
}

// TestPER0011TransferMissing 接收已具备，但第二步只有入职权或调动审批权被收回，拒绝核准。
func TestPER0011TransferMissing(t *testing.T) {
	a := routeTeam15(t)
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.account, "transfer_receive", "b")
	grant := a.transferGrant(t, a.account, "transfer_approve", "a")
	q := a.transferDecision11(t, 0)
	revokePolicy11(t, a.approvalEnv, grant)
	a.denyTransfer11(t, q)
}

// TestPER0011WrongTransferGrant 持通用复核及入职审批权，既不能新发旧步骤也不能代替真实调动资格。
func TestPER0011WrongTransferGrant(t *testing.T) {
	a, role := transferOffice11(t)
	legacy := routeSteps11("m2")
	legacy[0] = object{"step": 1, "mode": "ROLE", "roleId": role, "qualification": "review"}
	d := a.routeConfig11(t, "transfer", legacy)
	before := a.policyWrites11(t)
	r, err := configActor11(t, a.reader).ConfigurePolicy(t.Context(), d)
	if r != nil || !errors.Is(err, roles.ErrInvalid) || a.policyWrites11(t) != before {
		t.Fatal("通用复核资格签发了旧式分级调店规则", err)
	}
	a.denyTransfer11(t, a.transferDecision11(t, role))
}

// TestPER0011SingleForms 入职及其他非跨店表单均不能发布接收或分级复核步骤。
func TestPER0011SingleForms(t *testing.T) {
	a := ruleOffice11(t)
	maker := configActor11(t, a.reader)
	before := a.policyWrites11(t)
	for _, form := range []string{"entry", "exit", "term", "history", "resolution"} {
		// 即使两步均指定本人，不合法的节点仍须在准备时拒绝。
		for _, first := range []string{"receive", "review"} {
			steps := routeSteps11("m2")
			steps[0]["qualification"] = first
			r, err := maker.ConfigurePolicy(t.Context(), a.routeConfig11(t, form, steps))
			if r != nil || !errors.Is(err, roles.ErrInvalid) {
				t.Fatal("错误接受非跨店审批多步", form, first, err)
			}
		}
	}
	if before != a.policyWrites11(t) {
		t.Fatal("非法审批配置留下写入")
	}
}
