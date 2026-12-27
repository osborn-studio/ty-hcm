// 真实目录中入职终审资格不能通用于其他六种表单，历史采用也须有明确资格。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// historyApprove11 历史采用复核使用独立动作，不能借用入职审批。
func historyApprove11(items []object) []object {
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	p := approvalProfile("approve", fields)
	return append(items, object{"id": "per.history_approve", "action": "history_approve", "resource": "personnel", "name": "历史采用审批", "objects": items[0]["objects"], "profile": p})
}

// TestPER0011OwnApproval 所有非入职表单，审核候选人只持有入职审批不能签发。
func TestPER0011OwnApproval(t *testing.T) {
	a := ruleOffice11(t)
	for _, form := range []string{"term", "transfer", "secondment", "exit", "resolution", "history"} {
		t.Run(form, func(t *testing.T) {
			d := a.routeConfig11(t, form, routeSteps11(""))
			r, err := configActor11(t, a.reader).ConfigurePolicy(t.Context(), d)
			ensure(t, err)
			a.denyTransfer11(t, policyDecision11(t, a, r.ID, 0))
		})
	}
}

// TestPER0011HistoryApproval 独立历史审批资格足以核准规则，即使原入职审批资格已撤销。
func TestPER0011HistoryApproval(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(items []object) []object { return historyApprove11(ruleCatalog11(items)) })
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad))
	onboardFixture(t, a)
	perDirect(t, f, a.account, per.ConfigConfirm)
	perDirect(t, f, a.account, "history_approve")
	revokePolicy11(t, a, a.grant)
	a.publish11(t, a.routeConfig11(t, "history", routeSteps11("")), 0)
}
