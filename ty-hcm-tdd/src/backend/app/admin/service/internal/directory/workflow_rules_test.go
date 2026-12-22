package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"testing"
	"time"
)

// TestWorkflowNodes 非本企业目标、重复人员、混用目标和超长链一律拒绝。
func TestWorkflowNodes(t *testing.T) {
	x := &workSession{team: scopeproof.Team{Roles: map[int64]string{5: "自定义复核员"}, Members: map[uint32]*scopeproof.Colleague{1: {Person: "p1"}}}}
	x.Actor = roles.Actor{TenantID: 1, BookID: 2}
	x.team.Book = &ent.HcmBook{TimeZone: "Asia/Shanghai"}
	role := &api.FlowTarget{Mode: "ROLE", RoleId: 5}
	p := &api.FlowTarget{Mode: "PERSON", PersonKey: "p1"}
	for _, nodes := range [][]*api.FlowTarget{{}, {nil}, {{Mode: "ROLE", RoleId: 6}}, {{Mode: "PERSON", PersonKey: "other"}}, {{Mode: "MANAGER", RoleId: 5}}, {role, p, role}} {
		if _, err := x.makeNodes(nodes); err == nil {
			t.Fatal("非法固定链")
		}
	}
	nodes, err := x.makeNodes([]*api.FlowTarget{role, p})
	if err != nil || len(nodes) != 2 || nodes[0].Action != "review" || nodes[1].Action != "approve" {
		t.Fatal(nodes, err)
	}
	r := flow.Rule{TenantID: 1, BookID: 2, CompanyKey: "root", BusinessCode: "CREATE", FormKey: "org", Scope: []string{"root"}, Start: time.Now(), End: time.Now().Add(time.Hour), Nodes: nodes}
	if err = flow.CheckRule(r, []flow.Rule{r}); err != flow.ErrConflict {
		t.Fatal(err)
	}
}
