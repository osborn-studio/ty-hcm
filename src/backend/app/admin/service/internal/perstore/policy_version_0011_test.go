// 政策择期和版本交接只使用同一批合成版本，不依赖数据库和系统时钟。
package perstore

import (
	"testing"

	// 沿用人员领域的半开期间和业务错误。
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0011PolicyVersion 验证同一政策在核准交接前后的唯一适用版本。
func TestPER0011PolicyVersion(t *testing.T) {
	// 先验独立的择期与旧读权限，再验核准交接的结果可直接用于择期。
	t.Run("期间边界", checkPolicyDates)
	t.Run("状态过滤", checkPolicyStates)
	t.Run("旧读范围", checkPolicyLegacy)
	t.Run("企业和业务键", checkPolicyScope)
	t.Run("版本依据", checkPolicyEvidence)
	t.Run("后继收口", checkPolicyClosure)
	t.Run("同日换版", checkPolicyReplacement)
	t.Run("交接限制", checkPolicyGuards)
	t.Run("独立核准", checkPolicyReview)
}

// samplePolicyVersion 构造带核准依据的隔离样本。
func samplePolicyVersion(id int64, from, until string) policyVersion {
	// 摘要按旧查询采用的规范化对象计算。
	return policyVersion{
		scope:  policyScope{tenantID: 31, kind: "MATCH", key: "sample"},
		ref:    policyRef{id: id, revision: id + 10},
		period: orgfacts.Period{From: from, Until: until},
		state:  "CONFIRMED", maker: "maker", checker: "reviewer",
		spec: `{ "sample": true }`, digest: digest([]byte(`{"sample":true}`)), approvalRef: "evidence",
	}
}

// samplePolicyWrite 指定已按账套时区换算的自然日。
func samplePolicyWrite(row policyVersion, day string) policySelection {
	return policySelection{scope: row.scope, day: day, newWrite: true}
}

// expectPolicy 核对完整返回值，拒绝时不得泄露先前命中的版本。
func expectPolicy(t *testing.T, query policySelection, rows []policyVersion, want policyVersion) {
	t.Helper()
	// 零值代表应拒绝，其余场景必须精确返回原版本。
	got, err := query.selectVersion(rows)
	if (err != nil) != (want == (policyVersion{})) || got != want {
		t.Fatalf("择期得到 %v，错误 %v，期望 %v", got.ref, err, want.ref)
	}
}

// checkPolicyDates 验证半开期间、长期、空档和双命中，不依赖列表顺序。
func checkPolicyDates(t *testing.T) {
	first := samplePolicyVersion(1, "2028-02-28", "2028-03-01")
	next := samplePolicyVersion(2, "2028-03-01", "")
	rows := []policyVersion{next, first}
	// 闰日属于前版，交界日只属于后版。
	expectPolicy(t, samplePolicyWrite(first, "2028-02-28"), rows, first)
	expectPolicy(t, samplePolicyWrite(first, "2028-02-29"), rows, first)
	expectPolicy(t, samplePolicyWrite(first, "2028-03-01"), rows, next)
	expectPolicy(t, samplePolicyWrite(first, "2090-01-01"), rows, next)
	// 错日、无版本、过期和未生效都不得回退到最近版本。
	expectPolicy(t, samplePolicyWrite(first, "2028-02-30"), rows, policyVersion{})
	expectPolicy(t, samplePolicyWrite(first, "2028-02-27"), rows, policyVersion{})
	query := samplePolicyWrite(first, next.period.From)
	expectPolicy(t, query, nil, policyVersion{})
	expectPolicy(t, query, []policyVersion{first}, policyVersion{})
	// 在切换日分别制造断档和双命中。
	expectPolicy(t, query, []policyVersion{first, samplePolicyVersion(2, "2028-03-02", "")}, policyVersion{})
	expectPolicy(t, query, []policyVersion{next, samplePolicyVersion(1, "2028-02-28", "")}, policyVersion{})
}

// checkPolicyStates 未核、拒绝和作废记录既不能被选中，也不占用期间。
func checkPolicyStates(t *testing.T) {
	row := samplePolicyVersion(1, "2028-01-01", "")
	query := samplePolicyWrite(row, row.period.From)
	// 同期存在无效状态时仍须找到唯一的已核版本。
	for _, state := range []string{"REQUESTED", "DECLINED", "VOIDED"} {
		// 每种状态都单独验证无核准版本及有核准版本的结果。
		t.Run(state, func(t *testing.T) {
			other := samplePolicyVersion(2, row.period.From, "")
			other.state = state
			expectPolicy(t, query, []policyVersion{other}, policyVersion{})
			expectPolicy(t, query, []policyVersion{other, row}, row)
		})
	}
	// 未知状态不能隐式视为核准。
	row.state = "UNKNOWN"
	expectPolicy(t, query, []policyVersion{row}, policyVersion{})
}

// checkPolicyLegacy 旧读须明确绑定核准的原号和冻结版本，新写不能借用旧批核准。
func checkPolicyLegacy(t *testing.T) {
	old := samplePolicyVersion(1, "2028-01-01", "")
	old.state, old.maker, old.checker = "LEGACY", "", ""
	rows := []policyVersion{old}
	// 新写拒绝旧版，旧读缺核准同样拒绝。
	expectPolicy(t, samplePolicyWrite(old, old.period.From), rows, policyVersion{})
	query := policySelection{scope: old.scope, day: old.period.From}
	expectPolicy(t, query, rows, policyVersion{})
	// 批准对象和版号必须同时匹配。
	query.approvedRead = policyRef{id: 2, revision: old.ref.revision}
	expectPolicy(t, query, rows, policyVersion{})
	query.approvedRead = policyRef{id: old.ref.id, revision: 12}
	expectPolicy(t, query, rows, policyVersion{})
	query.approvedRead = old.ref
	expectPolicy(t, query, rows, old)
	// 旧读不能掩盖跨状态重叠，混入新写标志也不得放行。
	expectPolicy(t, query, append(rows, samplePolicyVersion(2, old.period.From, "")), policyVersion{})
	query.newWrite = true
	expectPolicy(t, query, rows, policyVersion{})
}

// checkPolicyScope 同一批输入也不能绕开企业、分类和规则号校验。
func checkPolicyScope(t *testing.T) {
	row := samplePolicyVersion(1, "2028-01-01", "")
	// 每类原有政策都能按独立业务键选取。
	for _, kind := range []string{"NUMBER", "MATCH", "TEMPLATE", "APPROVAL"} {
		// 仅授权旧读时也可以回读相符的已核准版本。
		row.scope.kind = kind
		expectPolicy(t, samplePolicyWrite(row, row.period.From), []policyVersion{row}, row)
		read := policySelection{scope: row.scope, day: row.period.From, approvedRead: row.ref}
		expectPolicy(t, read, []policyVersion{row}, row)
	}
	// 未知分类、空规则号、无效企业必须拒绝。
	row.scope.kind = "OTHER"
	expectPolicy(t, samplePolicyWrite(row, row.period.From), []policyVersion{row}, policyVersion{})
	row.scope.kind, row.scope.key = "MATCH", " "
	expectPolicy(t, samplePolicyWrite(row, row.period.From), []policyVersion{row}, policyVersion{})
	row.scope.tenantID, row.scope.key = 0, "sample"
	expectPolicy(t, samplePolicyWrite(row, row.period.From), []policyVersion{row}, policyVersion{})
}

// checkPolicyEvidence 逐项破坏企业、规则、期间和核准依据。
func checkPolicyEvidence(t *testing.T) {
	row := samplePolicyVersion(1, "2028-01-01", "")
	query := samplePolicyWrite(row, row.period.From)
	// 每项只改动一个条件。
	for name, damage := range policyDamageCases() {
		// 只使用本子项的独立副本。
		t.Run(name, func(t *testing.T) {
			bad := row
			damage(&bad)
			expectPolicy(t, query, []policyVersion{bad}, policyVersion{})
		})
	}
}

// policyDamageCases 各场景只破坏一个前提。
func policyDamageCases() map[string]func(*policyVersion) {
	return map[string]func(*policyVersion){
		"错企业": func(v *policyVersion) { v.scope.tenantID++ },
		"错分类": func(v *policyVersion) { v.scope.kind = "NUMBER" },
		"错键":  func(v *policyVersion) { v.scope.key = "other" },
		"无版号": func(v *policyVersion) { v.ref.revision = 0 },
		"无原号": func(v *policyVersion) { v.ref.id = 0 },
		// 保持业务日不变，仅破坏有效期或核准依据。
		"零长期间": func(v *policyVersion) { v.period.Until = v.period.From },
		"缺依据":  func(v *policyVersion) { v.approvalRef = " " },
		"摘要不符": func(v *policyVersion) { v.spec = `{"sample":false}` },
		"损坏内容": func(v *policyVersion) { v.spec = "{" },
		"同人已核": func(v *policyVersion) { v.checker = v.maker },
	}
}

// samplePolicyPair 前版已核，后版待核，两版内容不同。
func samplePolicyPair() (policyVersion, policyVersion, policyReview) {
	old := samplePolicyVersion(1, "2028-01-01", "")
	next := samplePolicyVersion(2, "2028-03-01", "")
	// 后继只有准备人，核准人由本次审批提供。
	next.state, next.checker = "REQUESTED", ""
	next.spec = `{"sample":false}`
	next.digest = digest([]byte(next.spec))
	return old, next, policyReview{checker: "independent"}
}

// checkPolicyClosure 更晚生效只收口一次，原摘要、依据和修订均保留。
func checkPolicyClosure(t *testing.T) {
	old, next, review := samplePolicyPair()
	change, err := planPolicyHandover(old, next, review)
	// 即使原版本已被采用，也只能改变开放上界及后继指向。
	prior := old
	prior.period.Until, prior.closedBy = next.period.From, next.ref.id
	expectPolicyChange(t, change, err, policyChange{prior: prior, next: next})
	// 拒绝对收口结果再次确认或缩短。
	expectPolicyDenied(t, change.prior, next, review)
	later := next
	later.ref, later.period.From = policyRef{id: 3, revision: 13}, "2028-02-01"
	expectPolicyDenied(t, change.prior, later, review)
	// 核准结果在交界日前后恰好命中一版。
	rows := []policyVersion{change.prior, change.next}
	expectPolicy(t, samplePolicyWrite(old, "2028-02-29"), rows, prior)
	expectPolicy(t, samplePolicyWrite(old, "2028-03-01"), rows, change.next)
}

// expectPolicyChange 逐字段比较处理结果，禁止改写旧版内容或摘要。
func expectPolicyChange(t *testing.T, got policyChange, err error, want policyChange) {
	t.Helper()
	// 只给待核版本补上核准状态和实际复核人。
	want.next.state, want.next.checker = "CONFIRMED", "independent"
	// 逐字段验证两版结果。
	if err != nil || got != want {
		t.Fatalf("交接结果与核准范围不符，错误 %v", err)
	}
}

// checkPolicyReplacement 同日须有未采用事实及作废核准，不得产生零长段。
func checkPolicyReplacement(t *testing.T) {
	old, next, review := samplePolicyPair()
	next.period.From = old.period.From
	// 缺少独立作废权限，或无法证明未被采用，均不得换版。
	review.priorUnused = true
	expectPolicyDenied(t, old, next, review)
	review.priorUnused, review.canVoid = false, true
	expectPolicyDenied(t, old, next, review)
	// 双条件齐备才允许原版作废，原始有效期保持不变。
	review.priorUnused = true
	change, err := planPolicyHandover(old, next, review)
	old.state = "VOIDED"
	expectPolicyChange(t, change, err, policyChange{prior: old, next: next})
	expectPolicy(t, samplePolicyWrite(old, old.period.From), []policyVersion{change.prior, change.next}, change.next)
}

// expectPolicyDenied 任何失败均不能提供部分收口或发布结果。
func expectPolicyDenied(t *testing.T, old, next policyVersion, review policyReview) {
	t.Helper()
	// 拒绝时两端均须为空。
	if got, err := planPolicyHandover(old, next, review); err == nil || got != (policyChange{}) {
		t.Fatalf("未完整拒绝政策交接，错误 %v", err)
	}
}

// checkPolicyGuards 校验前后版本的范围、身份、状态和连续性。
func checkPolicyGuards(t *testing.T) {
	// 每次从完好的版本对开始，避免其他错误遮蔽当前断言。
	for name, damage := range policyHandoverCases() {
		// 错误前件和后件均应阻止核准。
		t.Run(name, func(t *testing.T) {
			old, next, review := samplePolicyPair()
			damage(&old, &next)
			expectPolicyDenied(t, old, next, review)
		})
	}
	// 真实核准仅收口开放前版，有限版恰好相接同样整笔拒绝。
	old, next, review := samplePolicyPair()
	old.period.Until = next.period.From
	change, err := planPolicyHandover(old, next, review)
	if err != roles.ErrConflict || change != (policyChange{}) {
		t.Fatal("有限前版相接时未按发布事务拒绝", err)
	}
}

// policyHandoverCases 单独验证不可交接的组合。
func policyHandoverCases() map[string]func(*policyVersion, *policyVersion) {
	return map[string]func(*policyVersion, *policyVersion){
		"跨企业":      func(_, n *policyVersion) { n.scope.tenantID++ },
		"跨分类":      func(_, n *policyVersion) { n.scope.kind = "APPROVAL" },
		"跨规则":      func(_, n *policyVersion) { n.scope.key = "other" },
		"复用原号":     func(o, n *policyVersion) { n.ref.id = o.ref.id },
		"复用修订":     func(o, n *policyVersion) { n.ref.revision = o.ref.revision },
		"未核前版":     func(o, _ *policyVersion) { o.state = "REQUESTED" },
		"旧版不得发起新写": func(o, _ *policyVersion) { o.state = "LEGACY" },
		"重复核准":     func(_, n *policyVersion) { n.state = "CONFIRMED" },
		// 时间交集和原批准范围必须在发布前一并核查。
		"回溯":     func(_, n *policyVersion) { n.period.From = "2027-12-31" },
		"断档":     func(o, _ *policyVersion) { o.period.Until = "2028-02-29" },
		"缩短有限期":  func(o, _ *policyVersion) { o.period.Until = "2028-03-02" },
		"已指定后继":  func(o, _ *policyVersion) { o.closedBy = 3 },
		"后继已有后继": func(_, n *policyVersion) { n.closedBy = 3 },
		"后继零长":   func(_, n *policyVersion) { n.period.Until = n.period.From },
		"后继摘要不符": func(o, n *policyVersion) { n.digest = o.digest },
	}
}

// checkPolicyReview 实际自然人必须独立，待核行不能自带已核结论。
func checkPolicyReview(t *testing.T) {
	old, next, review := samplePolicyPair()
	// 实际核准人不能是准备人，也不能省略核准人。
	review.checker = next.maker
	// 同人核准必须明确返回无权操作。
	if got, err := planPolicyHandover(old, next, review); err != roles.ErrForbidden || got != (policyChange{}) {
		t.Fatalf("同一自然人复核应被拒绝，错误 %v", err)
	}
	review.checker = ""
	expectPolicyDenied(t, old, next, review)
	// 不能覆盖预填复核人，也不能丢失准备人。
	review.checker, next.checker = "independent", "other"
	expectPolicyDenied(t, old, next, review)
	next.checker, next.maker = "", ""
	expectPolicyDenied(t, old, next, review)
}
