// 菜单判断、审批和资料办理实际使用的动作，都须能在人事权限名单中登记。
package directory

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// TestPERCatalogMenuActions 菜单判断列出的每个动作都在名单内，遗留动作不得继续保留。
func TestPERCatalogMenuActions(t *testing.T) {
	names := per.PersonnelActionNames()
	for _, action := range menuCases(t) {
		if !slices.Contains(names, action) {
			t.Errorf("菜单判断使用了名单外的动作：%s", action)
		}
	}
}

// menuCases 从源码读取菜单判断的分支条件，以后新增的分支会自动纳入核对。
func menuCases(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "per_page_menu.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	ast.Inspect(file, func(n ast.Node) bool {
		// 只收集分支条件，页面名和动作后缀不在其中。
		if clause, ok := n.(*ast.CaseClause); ok {
			for _, v := range clause.List {
				actions = append(actions, caseText(t, v))
			}
		}
		return true
	})
	// 一个动作也没读到，说明源码写法已变，不能当作全部通过。
	if len(actions) == 0 {
		t.Fatal("没有读到菜单判断的动作")
	}
	return actions
}

// caseText 分支条件只接受文字常量，改用其他写法时须同时调整核对方式。
func caseText(t *testing.T, v ast.Expr) string {
	t.Helper()
	text, ok := v.(*ast.BasicLit)
	if !ok || text.Kind != token.STRING {
		t.Fatal("菜单判断出现无法核对的条件")
	}
	value, err := strconv.Unquote(text.Value)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// TestPERCatalogApprovalActions 各类单据由正式入口换算出的授权动作都在名单内。
func TestPERCatalogApprovalActions(t *testing.T) {
	names := per.PersonnelActionNames()
	for kind, v := range catalogTickets() {
		v.ticket = &ticket{workSession: &workSession{}}
		for _, action := range ticketActions(kind) {
			// 直接使用正式换算结果，不在测试里另抄对应关系。
			used := v.approvalRequest(&scopeproof.Colleague{}, action, "approve", "PENDING").Action
			if !slices.Contains(names, used) {
				t.Errorf("%s 单的 %s 使用了名单外的动作：%s", kind, action, used)
			}
		}
	}
}

// catalogTickets 列出全部单据种类，内容只保留决定授权动作的部分。
func catalogTickets() map[string]*approvalTicket {
	out := map[string]*approvalTicket{"ENTRY": {}, "HISTORY": {}, "PROFILE": {}, "RESTORE_EXIT": {}}
	out["HISTORY"].body.History = &historyBasis{}
	out["PROFILE"].body.Profile = &profilePayload{Field: "ID"}
	// 撤销已办离职使用单独的终审动作。
	out["RESTORE_EXIT"].body.Term = &perstore.TermProof{Axis: "EXIT"}
	out["RESTORE_EXIT"].body.ExitLink = &exitLink{Action: "RESTORE_EXIT"}
	for _, axis := range append(workAxes(), "PART_TIME", endPartAxis, endSupportAxis, "RESOLUTION") {
		v := &approvalTicket{}
		v.body.Term = &perstore.TermProof{Axis: axis, Service: "PER_MOVE"}
		out[axis] = v
	}
	return out
}

// ticketActions 返回一种单据从发起到执行会核对的动作。
func ticketActions(kind string) []string {
	actions := []string{"entry", "approve", "return", "withdraw", "recover", "exception_return", "cancel", "cancel_confirm", "terminate", "execute", "takeover"}
	switch kind {
	// 只有可能跨店的单据需要接收店确认。
	case "TRANSFER", "SECONDMENT", "PART_TIME":
		return append(actions, "receive")
	// 已办离职的三种关联变更各自送审。
	case "EXIT", "RESTORE_EXIT":
		return append(actions, "reschedule_exit", "cancel_exit", "restore_exit")
	}
	return actions
}

// TestPERCatalogProfileNames 资料办理换算后的对外名都在名单内，否则无法登记和授予。
func TestPERCatalogProfileNames(t *testing.T) {
	names := per.PersonnelActionNames()
	for _, action := range names {
		// 每个动作都要能在名单里找到授权时使用的名称。
		if !slices.ContainsFunc(names, func(name string) bool { return profileCatalogAction(name, action) }) {
			t.Errorf("动作 %s 的授权名称不在名单内", action)
		}
	}
}
