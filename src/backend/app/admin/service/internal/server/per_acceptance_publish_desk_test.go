// 待办入口按当前授权过滤：无审批资格是成功空集，仅有管理资格不算审批人，未登录是认证拒绝，格式错误另计。
package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// publishDeskBody 是只取待办页签的规范查询。
const publishDeskBody = `{"tab":"pending"}`

// publishNoDeskBody 是页签不在约定内的查询，只用于区分入参校验与授权。
const publishNoDeskBody = `{"tab":"unknown"}`

// publishDeskProbe 组成工作台查询，路径沿用审批模块常量。
func publishDeskProbe(body string) acceptanceProbe {
	return publishProbe(approvalPath+"desk", body)
}

// TestPERAcceptancePublishDeskVisibility 待办只对当前有审批资格者可见：空集、真实拒绝与格式错误分别核对。
func TestPERAcceptancePublishDeskVisibility(t *testing.T) {
	p := publishSetup(t)
	// 未登录是认证拒绝；尚无人事单据时，仅有管理资格的管理员得到成功空集。
	publishDeskEarly(t, p)
	out := p.env.submitApproval(t)
	// 有了待办之后：审批人可见，经办人是空集，管理员是真实拒绝，格式错误另计。
	publishDeskSeen(t, p.checker().send(t, publishDeskProbe(publishDeskBody)), out)
	before := publishSnapshot(t, p.env)
	publishDeskHidden(t, p)
	// 只读与被拒的请求不得改变任何表。
	publishUnchanged(t, before, publishSnapshot(t, p.env))
	// 撤回审批资格后，原审批人同样只能得到空集。
	p.env.revokeApproval(t)
	publishDeskEmpty(t, "撤权后的审批人", p.checker().send(t, publishDeskProbe(publishDeskBody)))
}

// publishDeskEarly 未登录是认证拒绝；尚无人事单据时，仅有管理资格的管理员得到成功空集。
func publishDeskEarly(t *testing.T, p *publishActors) {
	t.Helper()
	anonymous := publishDeskProbe(publishDeskBody)
	anonymous.session = ""
	acceptanceWant(t, anonymous, p.admin.send(t, anonymous), acceptanceLoginExpect())
	publishDeskEmpty(t, "尚无单据时的管理员", p.admin.send(t, publishDeskProbe(publishDeskBody)))
}

// publishDeskSeen 有审批资格者看到唯一待办，且就是刚送审的原单，作为空集并非无单的对照。
func publishDeskSeen(t *testing.T, got acceptanceReply, out object) {
	t.Helper()
	acceptanceWant(t, publishDeskProbe(publishDeskBody), got, acceptanceOf("", http.StatusOK, "", publishKindSeen))
	// 待办计数、条目数与原单编号三项对应。
	items, _ := got.body["items"].([]any)
	if got.body["pending"] != "1" || len(items) != 1 || fmt.Sprint(items[0].(object)["caseId"]) != fmt.Sprint(out["caseId"]) {
		t.Fatalf("独立审批人未看到唯一待办：计数 %v，条目 %d", got.body["pending"], len(items))
	}
}

// publishDeskEmpty 允许的 200 只能是空待办：计数为零，且正文不含任何待办字段。
func publishDeskEmpty(t *testing.T, who string, got acceptanceReply) {
	t.Helper()
	acceptanceWant(t, publishDeskProbe(publishDeskBody), got, publishEmpty())
	// 待办、总数、已办与受阻均为零。
	for _, key := range []string{"pending", "total", "handled", "blocked"} {
		if got.body[key] != "0" {
			t.Fatalf("%s 的工作台 %s 不为零", who, key)
		}
	}
	// 原始正文不得回显任何待办字段，只检查字段名而不记录正文。
	for _, key := range []string{"caseId", "acceptNo", "title", "actions"} {
		if strings.Contains(got.raw, `"`+key+`"`) {
			t.Fatalf("%s 的工作台回显了待办字段 %s", who, key)
		}
	}
}

// publishDeskHidden 有待办时：经办人是成功空集，管理员是真实拒绝，身份覆盖与未知页签只是入参错误。
func publishDeskHidden(t *testing.T, p *publishActors) {
	t.Helper()
	publishDeskEmpty(t, "经办人", p.reader().send(t, publishDeskProbe(publishDeskBody)))
	// 管理资格不等于自然人绑定：出现人事单据后管理员不再短路为空集，而是真实拒绝。
	acceptanceWant(t, publishDeskProbe(publishDeskBody), p.admin.send(t, publishDeskProbe(publishDeskBody)), acceptanceDeny(publishDeskBody))
	// 同一经办人的两种错误请求都只是 400，不计作授权拒绝。
	over, tab := publishDeskProbe(publishDeskBody), publishDeskProbe(publishNoDeskBody)
	over.path += acceptanceOverride
	for _, bad := range []acceptanceProbe{over, tab} {
		acceptanceWant(t, bad, p.reader().send(t, bad), acceptanceInvalid(""))
	}
}
