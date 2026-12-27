// 逐一通过原路由生成受理，再从独立回查入口校验表单和原操作。
package server_test

import (
	"slices"
	"testing"
)

// TestPER0018PublishReceipts 各类规则的发布和回执方法一一对应，不能跨域套用同一原件。
func TestPER0018PublishReceipts(t *testing.T) {
	a := legacyFixture18(t)
	saved := map[string]object{}
	ids := map[string]any{}
	for prefix, form := range map[string]string{"imports/history": "History", "resolutions": "Resolution", "exits": "Exit",
		"secondments": "Secondment", "transfers": "Transfer", "terms": "Term", "approvals": ""} {
		rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
		op := "PublishPersonnel" + form + "Rule"
		saved[op] = rule
		// 保存各业务实际发布的编号，用于切换后逐项核对受理回执。
		ids[op] = a.call(t, "enterprise-personnel/"+prefix+"/publish", rule, 200)["id"]
	}
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	verifyPublications18(t, a, saved, ids)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧回执查询改变了规则或受理")
	}
}

// verifyPublications18 有权者换方法不能取得其他原件，无权者按原方法也不能读取。
func verifyPublications18(t *testing.T, a *approvalEnv, saved map[string]object, ids map[string]any) {
	t.Helper()
	for op, rule := range saved {
		lookup := object{"operation": op, "rule": rule}
		a.reader.call(t, legacyLookup18, lookup, 403)
		if ids[op] == nil || a.call(t, legacyLookup18, lookup, 200)["ruleId"] != ids[op] {
			t.Fatal("原规则回执不匹配", op)
		}
		// 换用另一个真实表单仍要重新查证原方法。
		lookup["operation"] = "PublishPersonnelRule"
		if op == lookup["operation"] {
			lookup["operation"] = "PublishPersonnelExitRule"
		}
		a.call(t, legacyLookup18, lookup, 404)
	}
}

// legacyOrigin18 原命令和回查请求在各自的协议中一一对应。
type legacyOrigin18 struct {
	path  string // 原创建路径。
	op    string // 原方法名称。
	field string // 旧消息所在字段。
}

// read 原创建方法、原人、原对象和正确方法缺一不可。
func (o legacyOrigin18) read(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	row := a.reader.call(t, o.path+"create", q, 200)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	lookup := object{"operation": "CreatePersonnel" + o.op, o.field: q}
	a.checker.call(t, legacyLookup18, lookup, 403)
	out := a.reader.call(t, legacyLookup18, lookup, 200)
	lookup["operation"] = "CreatePersonnelTerm"
	a.reader.call(t, legacyLookup18, lookup, 400)
	if out["revisionId"] != row["revisionId"] || out["requestId"] != q["requestId"] || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("查错受理或重复创建", o.op)
	}
}

// TestPER0018ChangeReceipts 补齐与调动、异动共享命令域的支援、离职和身份更正。
func TestPER0018ChangeReceipts(t *testing.T) {
	t.Run("支援", func(t *testing.T) {
		a := loanSetup(t)
		legacyOrigin18{loanPath, "Secondment", "term"}.read(t, a.approvalEnv, a.loanSource(t, a.loanSpec(t)))
	})
	t.Run("离职", func(t *testing.T) {
		a := exitSetup(t)
		legacyOrigin18{exitPath, "Exit", "exit"}.read(t, a.approvalEnv, a.exitSource(t, exitList()))
	})
	t.Run("身份更正", func(t *testing.T) {
		a := resolutionSetup(t)
		q := a.resolutionSource(t, "NUMBER", resolutionNumber())
		legacyOrigin18{resolutionPath, "Resolution", "term"}.read(t, a.approvalEnv, q)
	})
}
