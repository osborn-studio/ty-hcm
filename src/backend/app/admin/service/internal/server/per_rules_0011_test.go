// 保留原规则回查协议，逐一核对每种表单和历史核准状态。
package server_test

import (
	"fmt"
	"testing"
)

// TestPER0011PersonnelRules 七条合法发布路径都应在同一账套的规则回查中出现。
func TestPER0011PersonnelRules(t *testing.T) {
	p := publishSetup(t)
	for _, f := range publishForms() {
		p.publishOnce(t, f)
	}
	got := p.admin.send(t, publishRulesProbe())
	acceptanceWant(t, publishRulesProbe(), got, publishEmpty())
	rules, _ := got.body["rules"].([]any)
	reviews, _ := got.body["reviews"].([]any)
	if len(rules) != len(publishForms()) || len(reviews) != len(rules) {
		t.Fatalf("应有七种表单和状态，得到 %d 条规则、%d 个状态", len(rules), len(reviews))
	}
	// 原协议直接发布只证明旧规则，不能据此标成已双人核准。
	checkReviews11(t, p, reviews)
	publishRulesDenied(t, p)
}

// checkReviews11 核对发布原号，不显示原配置、身份证明、准备人或复核人账号。
func checkReviews11(t *testing.T, p *publishActors, reviews []any) {
	t.Helper()
	forms := map[string]string{}
	for _, v := range reviews {
		r := v.(object)
		if r["state"] != "LEGACY" || r["kind"] != "APPROVAL" || r["spec"] != nil || r["maker"] != nil || r["checker"] != nil {
			t.Fatal("核对状态或字段范围不符")
		}
		forms[fmt.Sprint(r["ruleId"])] = fmt.Sprint(r["formKey"])
	}
	// 以原回执逐项核对。
	for i, f := range publishForms() {
		if forms[fmt.Sprint(p.done[i].reply.body["id"])] != f.form {
			t.Fatal("缺失本次发布的原号或类型")
		}
	}
}
