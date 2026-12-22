// 验证统一授权决策的来源、拒绝原因及只读边界。
package policy

import (
	"reflect"
	"testing"
	"time"
)

// decisionCase 描述一笔请求及其期望决策。
type decisionCase struct {
	name    string   // 场景名称
	request Request  // 业务请求
	grants  []Grant  // 原授权切片
	want    Decision // 期望决策
}

// TestDecideApprovalSource 验证结果指向实际批准请求的授权。
func TestDecideApprovalSource(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	disabled := allowed(now)
	disabled.Enabled = false
	cases := []decisionCase{
		{name: "第二份授权批准", request: sample(now), grants: []Grant{disabled, allowed(now)},
			want: Decision{Allowed: true, Reason: "ALLOWED", Index: 1}},
	}
	runDecisions(t, cases)
}

// TestDecidePersonalDenyFirst 验证个人显式拒绝不受授权顺序影响。
func TestDecidePersonalDenyFirst(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	deny := allowed(now)
	deny.Deny = true
	deny.Enabled = false
	deny.Objects = nil
	cases := []decisionCase{
		{name: "批准后拒绝", request: sample(now), grants: []Grant{allowed(now), deny},
			want: Decision{Reason: "EXPLICIT_DENY", Index: 1}},
		{name: "拒绝后批准", request: sample(now), grants: []Grant{deny, allowed(now)},
			want: Decision{Reason: "EXPLICIT_DENY", Index: 0}},
	}
	runDecisions(t, cases)
}

// TestDecideFieldUseIsolation 验证原值与掩码用途不能互相替代。
func TestDecideFieldUseIsolation(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	rawGrant := allowed(now)
	rawGrant.Fields = map[string][]string{"wage": {"raw"}}
	maskedGrant := allowed(now)
	maskedGrant.Fields = map[string][]string{"wage": {"masked"}}
	rawRequest := requestWithField(sample(now), "raw")
	maskedRequest := requestWithField(sample(now), "masked")
	cases := []decisionCase{
		{name: "掩码不能查看原值", request: rawRequest, grants: []Grant{maskedGrant},
			want: Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}},
		{name: "原值不能替代掩码", request: maskedRequest, grants: []Grant{rawGrant},
			want: Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}},
		{name: "原值独立批准", request: rawRequest, grants: []Grant{maskedGrant, rawGrant},
			want: Decision{Allowed: true, Reason: "ALLOWED", Index: 1}},
		{name: "掩码独立批准", request: maskedRequest, grants: []Grant{rawGrant, maskedGrant},
			want: Decision{Allowed: true, Reason: "ALLOWED", Index: 1}},
	}
	runDecisions(t, cases)
}

// TestDecideRejectsMenuActionComposition 验证菜单与动作不可跨授权拼接。
func TestDecideRejectsMenuActionComposition(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	menuOnly := allowed(now)
	menuOnly.Action = ""
	actionOnly := allowed(now)
	actionOnly.Menu = ""
	want := Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}
	runDecisions(t, []decisionCase{{name: "菜单动作拆分", request: sample(now), grants: []Grant{menuOnly, actionOnly}, want: want}})
}

// TestDecideRejectsWrongFlowNode 验证流程节点不符时没有完整授权。
func TestDecideRejectsWrongFlowNode(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	request := sample(now)
	request.Node = "other"
	want := Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}
	runDecisions(t, []decisionCase{{name: "节点不符", request: request, grants: []Grant{allowed(now)}, want: want}})
}

// TestDecideSelfReview 验证同一自然人经办与复核必须回避。
func TestDecideSelfReview(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	request := sample(now)
	request.Actor = request.Maker
	want := Decision{Reason: "SELF_REVIEW", Index: -1}
	runDecisions(t, []decisionCase{{name: "重复自然人", request: request, grants: []Grant{allowed(now)}, want: want}})
}

// TestDecideInvalidRequest 验证无效请求与授权不足具有不同原因。
func TestDecideInvalidRequest(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	request := sample(now)
	request.Objects = nil
	want := Decision{Reason: "INVALID_REQUEST", Index: -1}
	runDecisions(t, []decisionCase{{name: "缺少对象", request: request, grants: []Grant{allowed(now)}, want: want}})
}

// TestDecideAccountBoundaries 验证其他企业或账套的授权不能命中。
func TestDecideAccountBoundaries(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	otherTenant := allowed(now)
	otherTenant.Tenant++
	otherBook := allowed(now)
	otherBook.Book++
	want := Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}
	cases := []decisionCase{
		{name: "跨企业", request: sample(now), grants: []Grant{otherTenant}, want: want},
		{name: "跨账套", request: sample(now), grants: []Grant{otherBook}, want: want},
	}
	runDecisions(t, cases)
}

// TestDecideValidityBoundaries 验证授权时点含起点、不含终点及业务日闭区间。
func TestDecideValidityBoundaries(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	grant := allowed(now)
	allowedAtStart := Decision{Allowed: true, Reason: "ALLOWED", Index: 0}
	noGrant := Decision{Reason: "NO_COMPLETE_GRANT", Index: -1}
	cases := []decisionCase{
		{name: "生效前", request: requestAt(sample(now), now.Add(-time.Nanosecond)), grants: []Grant{grant}, want: noGrant},
		{name: "生效起点", request: sample(now), grants: []Grant{grant}, want: allowedAtStart},
		{name: "到期时刻", request: requestAt(sample(now), now.Add(time.Hour)), grants: []Grant{grant}, want: noGrant},
		{name: "业务日前一天", request: requestOn(sample(now), "2026-03-31"), grants: []Grant{grant}, want: noGrant},
		{name: "首个业务日", request: requestOn(sample(now), "2026-04-01"), grants: []Grant{grant}, want: allowedAtStart},
		{name: "最后业务日", request: requestOn(sample(now), "2026-04-30"), grants: []Grant{grant}, want: allowedAtStart},
		{name: "业务日后一天", request: requestOn(sample(now), "2026-05-01"), grants: []Grant{grant}, want: noGrant},
	}
	runDecisions(t, cases)
}

// TestDecideInputsReadOnly 验证决策不修改请求、授权及其引用字段。
func TestDecideInputsReadOnly(t *testing.T) {
	now := time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)
	request := sample(now)
	grants := []Grant{allowed(now)}
	originalRequest := sample(now)
	originalGrants := []Grant{allowed(now)}
	Decide(request, grants)
	// 请求及其全部嵌套引用都应保持原值。
	if !reflect.DeepEqual(request, originalRequest) || !reflect.DeepEqual(grants, originalGrants) {
		t.Fatalf("决策修改了输入：请求 %+v，授权 %+v", request, grants)
	}
}

// runDecisions 执行场景并核对 Allows 只返回相同的允许状态。
func runDecisions(t *testing.T, cases []decisionCase) {
	t.Helper()
	for _, tc := range cases {
		// 每个场景独立运行，便于定位来源和原因。
		t.Run(tc.name, func(t *testing.T) {
			got := Decide(tc.request, tc.grants)
			if got != tc.want {
				t.Errorf("期望决策 %+v，实际 %+v", tc.want, got)
			}
			if allowed := Allows(tc.request, tc.grants); allowed != got.Allowed {
				t.Errorf("Allows 为 %v，Decide.Allowed 为 %v", allowed, got.Allowed)
			}
		})
	}
}

// requestWithField 返回使用指定字段用途的请求副本。
func requestWithField(r Request, use string) Request {
	r.Fields = map[string]string{"wage": use}
	return r
}

// requestAt 返回指定授权时点的请求副本。
func requestAt(r Request, at time.Time) Request {
	r.At = at
	return r
}

// requestOn 返回指定历史业务日的请求副本。
func requestOn(r Request, date string) Request {
	r.Date = date
	return r
}
