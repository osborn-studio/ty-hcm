// 同一条政策可以服务两个实际门店场景，冻结不能修改已签发的规则本体。
package flow

import (
	"errors"
	"testing"
)

// TestPER0015RouteSelection 新单不允许把历史复核当作接收或跳过实际接收。
func TestPER0015RouteSelection(t *testing.T) {
	approve := Node{Code: "approve", Action: "approve", Mode: "PERSON", PersonKey: "checker"}
	receive := Node{Code: "receive", Action: "receive", Mode: "PERSON", PersonKey: "receiver"}
	review := Node{Code: "review", Action: "review", Mode: "PERSON", PersonKey: "reviewer"}
	for _, form := range []string{"transfer", "secondment"} {
		nodes := []Node{receive, approve}
		actual, err := PersonnelNodes(form, nodes, false)
		if err != nil || len(actual) != 1 || actual[0] != approve {
			t.Fatal("同店应只取末步")
		}
		// 实际步骤的副本不能更改同一规则随后承接的跨店单。
		actual[0] = review
		all, err := PersonnelNodes(form, nodes, true)
		if err != nil || len(all) != 2 || all[0] != receive || all[1] != approve {
			t.Fatal("原规则被修改")
		}
		rejectSteps15(t, form, approve, review)
	}
}

// rejectSteps15 缺接收与旧式复核分别提示，禁止静默转换。
func rejectSteps15(t *testing.T, form string, approve, review Node) {
	t.Helper()
	if _, err := PersonnelNodes(form, []Node{approve}, true); !errors.Is(err, ErrMissingReceiptStep) {
		t.Fatal("跨店没有接收仍可送审")
	}
	for _, cross := range []bool{true, false} {
		if _, err := PersonnelNodes(form, []Node{review, approve}, cross); !errors.Is(err, ErrRepublishPersonnel) {
			t.Fatal("旧分级规则仍可新送审")
		}
	}
}
