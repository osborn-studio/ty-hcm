// 办理入口只接服务端命令。检查缺少真实会话或把起草和决策混用的拒绝。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0011ConfigCommand 业务动作从实际命令推导，不接受没有账号和企业成员的调用。
func TestPER0011ConfigCommand(t *testing.T) {
	var a SelfAccess
	q := PolicyCommand{Request: "r-11", Draft: &perstore.PolicyDraft{Kind: "TEMPLATE", Key: "A"}}
	if v, err := a.ConfigurePolicy(t.Context(), q); v != nil || err == nil {
		t.Fatal("无选账会话可办理")
	}
	// 两种操作必须分别受理。
	q.Decision = &perstore.PolicyDecision{ID: 12, Revision: 2, Kind: "TEMPLATE", Key: "A"}
	if _, err := q.action(); err == nil {
		t.Fatal("接受了同时准备和核对")
	}
	checkDecisionAction(t, q)
}

// checkDecisionAction 核准和拒绝对应独立受理域。
func checkDecisionAction(t *testing.T, q PolicyCommand) {
	t.Helper()
	q.Draft = nil
	act, err := q.action()
	if err != nil || act != "PER_CONFIG_CONFIRM" {
		t.Fatal("核对缺少独立命令域")
	}
	q.Decision.Decline = true
	act, err = q.action()
	if err != nil || act != "PER_CONFIG_DECLINE" {
		t.Fatal("拒绝借用核准命令域")
	}
}
