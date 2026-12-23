// 规则入口只对具备管理资格者可见：业务登录无管理资格是真实拒绝，空集与格式错误分别核对。
package server_test

import (
	"fmt"
	"testing"
)

// publishRulesProbe 是规则入口的规范查询：空消息，不带任何覆盖。
func publishRulesProbe() acceptanceProbe {
	return publishProbe(approvalPath+"rules", acceptanceEmpty)
}

// TestPERAcceptancePublishRulesVisibility 无管理资格者读不到任何规则；管理资格在发布前得到空集，发布后恰好看到已发布的那一条。
func TestPERAcceptancePublishRulesVisibility(t *testing.T) {
	p := publishSetup(t)
	// 未登录是认证拒绝，不能与规则为空混同。
	publishRulesAnonymous(t, p.admin)
	// 尚未发布时管理资格得到成功空集；业务身份是真实拒绝，格式错误另计。
	publishRulesEmpty(t, p.admin.send(t, publishRulesProbe()))
	publishRulesDenied(t, p)
	// 有权者实际发布入职规则后，管理资格回读到的恰好是这一条，业务身份仍被真实拒绝。
	p.publishOnce(t, publishForms()[0])
	publishRulesListed(t, p)
}

// publishRulesAnonymous 不带会话读取规则只能是认证拒绝。
func publishRulesAnonymous(t *testing.T, c acceptanceClient) {
	t.Helper()
	probe := publishRulesProbe()
	probe.session = ""
	acceptanceWant(t, probe, c.send(t, probe), acceptanceLoginExpect())
}

// publishRulesEmpty 允许的 200 只能是空规则集：没有任何规则、范围或人员，但保留当前配置版本。
func publishRulesEmpty(t *testing.T, got acceptanceReply) {
	t.Helper()
	acceptanceWant(t, publishRulesProbe(), got, publishEmpty())
	publishNoItems(t, "规则视图", got, "rules", "scopes", "people", "roles")
	// 配置版本以十进制文本给出，后续发布必须携带它。
	if version, ok := got.body["guard"].(string); !ok || version == "" {
		t.Fatal("规则视图未返回当前配置版本")
	}
}

// publishNoItems 核对成功响应中列出的键都不是非空数组，ProtoJSON 会省略空数组。
func publishNoItems(t *testing.T, what string, got acceptanceReply, keys ...string) {
	t.Helper()
	// 逐个键核对，出现任何条目都视为泄露或预期之外的内容。
	for _, key := range keys {
		if sizeOf(got.body[key]) != 0 {
			t.Fatalf("%s 返回了预期外的 %s 条目", what, key)
		}
	}
}

// publishRulesDenied 两名业务身份以规范正文读取规则只能是真实授权拒绝，格式错误另计。
func publishRulesDenied(t *testing.T, p *publishActors) {
	t.Helper()
	before := publishSnapshot(t, p.env)
	probe := publishRulesProbe()
	// 逐个业务身份核对：合法正文被真实拒绝，身份覆盖只是解析错误。
	for _, c := range p.business {
		over := publishRulesProbe()
		over.path += acceptanceOverride
		acceptanceWant(t, probe, c.send(t, probe), acceptanceDeny(acceptanceEmpty))
		acceptanceWant(t, over, c.send(t, over), acceptanceInvalid(""))
	}
	// 只读与被拒的读取不得改变任何表。
	publishUnchanged(t, before, publishSnapshot(t, p.env))
}

// publishRulesListed 发布入职规则后，管理资格回读到的恰好是这一条；业务身份在同一时点仍被真实拒绝。
func publishRulesListed(t *testing.T, p *publishActors) {
	t.Helper()
	got := p.admin.send(t, publishRulesProbe())
	acceptanceWant(t, publishRulesProbe(), got, publishEmpty())
	// 入职规则只能有一条，编号与刚发布的回执一致，其他类别仍为空。
	rules, _ := got.body["rules"].([]any)
	if len(rules) != 1 || fmt.Sprint(rules[0].(object)["id"]) != fmt.Sprint(p.done[0].reply.body["id"]) {
		t.Fatalf("规则视图应恰好返回刚发布的入职规则，实际 %d 条", len(rules))
	}
	publishNoItems(t, "规则视图", got, "scopes", "people", "roles")
	publishRulesDenied(t, p)
}
