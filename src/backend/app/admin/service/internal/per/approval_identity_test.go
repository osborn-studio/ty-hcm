// 独立审批的身份回避只用合成候选核对：按原键及核准别名滤除本人、多账号、合并前后同人和同一人的委托，其余交固定流程。
package per_test

import (
	"cmp"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	// 复用平台既有路由和状态决定。
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowroute"
	"go-wind-admin/app/admin/service/internal/per"
)

// identityNow 是合成判定请求共用的核权时刻。
var identityNow = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

// identityActor 造一位已核验的合成身份：成员号与绑定号同值，自然人键由参数给出。
func identityActor(id uint32, key string) flow.Actor {
	return flow.Actor{MemberID: id, BindingID: int64(id), PersonKey: key}
}

// identityBase 造人事表单送审节点的判定请求：经办与提交为同一自然人，尚无候选。
func identityBase() flow.Resolution {
	return flow.Resolution{
		TenantID: 1, BookID: 1, BusinessCode: "PER", NodeCode: "submit", ScopeKey: "STORE-1",
		OwnerKey: "OWNER", SubmitterKey: "OWNER", At: identityNow,
	}
}

// identitySelf 造应办人本人办理的候选，双方均已获权。
func identitySelf(a flow.Actor) flow.Candidate {
	return flow.Candidate{Principal: a, Assignee: a, PrincipalAllowed: true, AssigneeAllowed: true}
}

// identityDelegated 造一条已批准且在有效期内的委托候选：委托人 principal、受托人 assignee，双方均已获权，范围含当前门店。
func identityDelegated(principal, assignee flow.Actor) flow.Candidate {
	return flow.Candidate{Principal: principal, Assignee: assignee, PrincipalAllowed: true, AssigneeAllowed: true,
		Delegation: &flow.Delegation{TenantID: 1, BookID: 1, BusinessCode: "PER", NodeCode: "submit", Scope: []string{"STORE-1"},
			Principal: principal, Delegate: assignee, Start: identityNow.Add(-time.Hour), End: identityNow.Add(time.Hour), Approved: true}}
}

// identityClone 深拷贝判定请求，用于在调用前留下输入快照。
func identityClone(r flow.Resolution) flow.Resolution {
	out := r
	out.Candidates = append([]flow.Candidate(nil), r.Candidates...)
	for i, c := range out.Candidates {
		// 候选是值拷贝，委托仍指向入参的那一份，需另行复制。
		if c.Delegation != nil {
			d := *c.Delegation
			d.Scope = append([]string(nil), c.Delegation.Scope...)
			out.Candidates[i].Delegation = &d
		}
	}
	return out
}

// identityCheck 调用被测入口，先核对请求和别名表都没有被改动，再返回结果。
func identityCheck(t *testing.T, r flow.Resolution, aliases map[string]string) (flow.Resolution, error) {
	t.Helper()
	before, table := identityClone(r), maps.Clone(aliases)
	out, err := per.IndependentResolution(r, aliases)
	if !reflect.DeepEqual(r, before) || !reflect.DeepEqual(aliases, table) {
		t.Fatalf("输入被改动：请求 %+v，别名 %v", r, aliases)
	}
	return out, err
}

// identityKeepCase 描述一类应当原样保留的候选。
type identityKeepCase struct {
	name       string            // 场景
	aliases    map[string]string // 核准别名表
	candidates []flow.Candidate  // 候选
}

// 与经办和提交无关的本人候选和委托候选原样保留：键、身份、授权和委托内容不改写，也不原地改输入。
func TestPERApprovalIdentityKeepsIndependent(t *testing.T) {
	m2, m3 := identityActor(2, "M2"), identityActor(3, "M3")
	cases := []identityKeepCase{
		{"本人办理", nil, []flow.Candidate{identitySelf(m2)}},
		{"委托办理", nil, []flow.Candidate{identityDelegated(m2, m3)}},
		{"别名表只含无关条目", map[string]string{"X": "Y", "Y": "Z"}, []flow.Candidate{identitySelf(m2)}},
		{"候选自己的别名与本人无关", map[string]string{"M2": "M9"}, []flow.Candidate{identitySelf(m2)}},
	}
	// 候选人和别名均须按原输入回读。
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := identityBase()
			r.Candidates = tc.candidates
			out, err := identityCheck(t, r, tc.aliases)
			if err != nil || !reflect.DeepEqual(out, r) {
				t.Fatalf("独立候选应原样保留：err=%v\n得 %+v\n望 %+v", err, out, r)
			}
		})
	}
}

// identityCase 描述一类需要回避的候选及期望的过滤结果。
type identityCase struct {
	name       string            // 场景
	owner      string            // 经办自然人键，空取 OWNER
	submitter  string            // 提交自然人键，空取 OWNER
	aliases    map[string]string // 核准别名表
	candidates []flow.Candidate  // 过滤前的候选
	kept       int               // 过滤后剩余候选数
	want       error             // 固定流程的核对结果，nil 表示唯一可指派
}

// runPERApprovalIdentity 逐场景核对剩余候选数和核对结果，并确认输入未被改动。
func runPERApprovalIdentity(t *testing.T, cases []identityCase) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := identityBase()
			r.OwnerKey, r.SubmitterKey = cmp.Or(tc.owner, "OWNER"), cmp.Or(tc.submitter, "OWNER")
			r.Candidates = tc.candidates
			out, err := identityCheck(t, r, tc.aliases)
			if len(out.Candidates) != tc.kept || !errors.Is(err, tc.want) {
				t.Fatalf("剩余 %d 个候选（望 %d），核对 %v（望 %v）", len(out.Candidates), tc.kept, err, tc.want)
			}
		})
	}
}

// 与经办或提交为同一自然人的候选一律回避：本人、多账号、合并前后的键，含多级别名链。
func TestPERApprovalIdentityFiltersSelfApproval(t *testing.T) {
	merged, chain := map[string]string{"OWNER": "NEW"}, map[string]string{"OLD": "MID", "MID": "NEW"}
	cases := []identityCase{
		{"经办本人", "", "", nil, []flow.Candidate{identitySelf(identityActor(1, "OWNER"))}, 0, flow.ErrNoApprover},
		{"经办另一账号", "", "", nil, []flow.Candidate{identitySelf(identityActor(7, "OWNER"))}, 0, flow.ErrNoApprover},
		{"提交人本人", "", "SUB", nil, []flow.Candidate{identitySelf(identityActor(4, "SUB"))}, 0, flow.ErrNoApprover},
		// 回避同时覆盖提交人。
		{"提交人合并后的账号", "", "SUB", map[string]string{"SUB": "SNEW"}, []flow.Candidate{identitySelf(identityActor(4, "SNEW"))}, 0, flow.ErrNoApprover},
		{"合并后的账号", "", "", merged, []flow.Candidate{identitySelf(identityActor(8, "NEW"))}, 0, flow.ErrNoApprover},
		{"合并前的旧键账号", "", "", map[string]string{"OLD": "OWNER"}, []flow.Candidate{identitySelf(identityActor(9, "OLD"))}, 0, flow.ErrNoApprover},
		{"多级链末端", "OLD", "", chain, []flow.Candidate{identitySelf(identityActor(8, "NEW"))}, 0, flow.ErrNoApprover},
		{"多级链中间键", "OLD", "", chain, []flow.Candidate{identitySelf(identityActor(6, "MID"))}, 0, flow.ErrNoApprover},
	}
	runPERApprovalIdentity(t, cases)
}

// 委托双方都必须独立：代理给本人、本人委托他人、代理给提交人，以及委托双方本是同一自然人都回避。
func TestPERApprovalIdentityFiltersDelegated(t *testing.T) {
	m2, m3 := identityActor(2, "M2"), identityActor(3, "M3")
	cases := []identityCase{
		{"代理给经办另一账号", "", "", nil, []flow.Candidate{identityDelegated(m2, identityActor(7, "OWNER"))}, 0, flow.ErrNoApprover},
		{"代理给合并后的账号", "", "", map[string]string{"OWNER": "NEW"}, []flow.Candidate{identityDelegated(m2, identityActor(8, "NEW"))}, 0, flow.ErrNoApprover},
		{"经办委托他人", "", "", nil, []flow.Candidate{identityDelegated(identityActor(1, "OWNER"), m3)}, 0, flow.ErrNoApprover},
		{"合并后的账号委托他人", "", "", map[string]string{"OWNER": "NEW"}, []flow.Candidate{identityDelegated(identityActor(8, "NEW"), m3)}, 0, flow.ErrNoApprover},
		{"代理给提交人", "", "SUB", nil, []flow.Candidate{identityDelegated(m2, identityActor(4, "SUB"))}, 0, flow.ErrNoApprover},
		{"委托双方是同一人的两个账号", "", "", nil, []flow.Candidate{identityDelegated(identityActor(5, "P5"), identityActor(6, "P5"))}, 0, flow.ErrNoApprover},
		{"委托双方经合并成为同一人", "", "", map[string]string{"OLD5": "NEW5"}, []flow.Candidate{identityDelegated(identityActor(5, "OLD5"), identityActor(6, "NEW5"))}, 0, flow.ErrNoApprover},
	}
	runPERApprovalIdentity(t, cases)
}

// 需回避的候选与其他独立候选并存时只滤去前者，剩下唯一独立候选人时可指派。
func TestPERApprovalIdentityFiltersAmongOthers(t *testing.T) {
	m2, m3, m5 := identityActor(2, "M2"), identityActor(3, "M3"), identityActor(5, "M5")
	merged := map[string]string{"OWNER": "NEW"}
	cases := []identityCase{
		{"经办另一账号与独立应办人并存", "", "", nil, []flow.Candidate{identitySelf(identityActor(7, "OWNER")), identitySelf(m2)}, 1, nil},
		{"合并后账号与独立委托并存", "", "", merged, []flow.Candidate{identitySelf(identityActor(8, "NEW")), identityDelegated(m2, m3)}, 1, nil},
		{"代理给本人的委托与独立应办人并存", "", "", merged, []flow.Candidate{identityDelegated(m2, identityActor(8, "NEW")), identitySelf(m5)}, 1, nil},
		{"同一人的委托与独立应办人并存", "", "", nil, []flow.Candidate{identityDelegated(identityActor(5, "P5"), identityActor(6, "P5")), identitySelf(m2)}, 1, nil},
	}
	runPERApprovalIdentity(t, cases)
}

// 人事之外的业务没有核准别名的依据，本入口一律拒绝且不返回候选。
func TestPERApprovalIdentityRejectsOtherBusiness(t *testing.T) {
	for _, code := range []string{"ORG", "per", "PER ", "", "PERSON"} {
		r := identityBase()
		r.BusinessCode, r.Candidates = code, []flow.Candidate{identitySelf(identityActor(2, "M2"))}
		out, err := identityCheck(t, r, nil)
		if !errors.Is(err, flow.ErrInvalid) || len(out.Candidates) != 0 {
			t.Fatalf("业务码 %q 应按无效输入拒绝，得 (%+v, %v)", code, out, err)
		}
	}
}

// 核准别名表里任何空白或非法键都让整表不可信，即使与本次候选无关也拒绝。
func TestPERApprovalIdentityRejectsBadAliasKeys(t *testing.T) {
	over := strings.Repeat("K", 65)
	bad := []map[string]string{
		{"": "A"}, {"A": ""}, {" A": "B"}, {"A ": "B"}, {"A": " B"}, {"A": "B "}, {"A": "B\n"}, {"A": "B\t"},
		{"\xff": "B"}, {"A": "\xff"}, {over: "B"}, {"A": over},
	}
	// 异常别名不得回退为直接审批。
	for _, aliases := range bad {
		r := identityBase()
		r.Candidates = []flow.Candidate{identitySelf(identityActor(2, "M2"))}
		out, err := identityCheck(t, r, aliases)
		if !errors.Is(err, flow.ErrInvalid) || len(out.Candidates) != 0 {
			t.Fatalf("别名表 %q 应按无效输入拒绝，得 (%+v, %v)", aliases, out, err)
		}
	}
}

// 稳定键长度上限内的别名合法，不影响与本人无关的候选。
func TestPERApprovalIdentityAcceptsBoundaryAliasKeys(t *testing.T) {
	limit := strings.Repeat("K", 64)
	for _, aliases := range []map[string]string{{limit: "B"}, {"A": limit}} {
		r := identityBase()
		r.Candidates = []flow.Candidate{identitySelf(identityActor(2, "M2"))}
		if out, err := identityCheck(t, r, aliases); err != nil || len(out.Candidates) != 1 {
			t.Fatalf("合法别名表不应影响独立候选，得 (%+v, %v)", out, err)
		}
	}
}

// 与本次核对相关的别名链成环时无法判断是否同一人，一律按无效输入拒绝。
func TestPERApprovalIdentityRejectsRelevantCycles(t *testing.T) {
	m2, m3 := identityActor(2, "M2"), identityActor(3, "M3")
	cases := []identityCase{
		{"经办链成环", "", "", map[string]string{"OWNER": "X", "X": "OWNER"}, []flow.Candidate{identitySelf(m2)}, 0, flow.ErrInvalid},
		{"提交人链成环", "", "SUB", map[string]string{"SUB": "S2", "S2": "SUB"}, []flow.Candidate{identitySelf(m2)}, 0, flow.ErrInvalid},
		{"应办人链成环", "", "", map[string]string{"M2": "M3", "M3": "M2"}, []flow.Candidate{identitySelf(m2)}, 0, flow.ErrInvalid},
		{"受托人链成环", "", "", map[string]string{"M3": "M4", "M4": "M3"}, []flow.Candidate{identityDelegated(m2, m3)}, 0, flow.ErrInvalid},
		{"应办人链自指", "", "", map[string]string{"M2": "M2"}, []flow.Candidate{identitySelf(m2)}, 0, flow.ErrInvalid},
	}
	runPERApprovalIdentity(t, cases)
	// 与经办、提交和候选都无关的环不被触及，不影响本次核对。
	r := identityBase()
	r.Candidates = []flow.Candidate{identitySelf(m2)}
	if out, err := identityCheck(t, r, map[string]string{"X": "Y", "Y": "X"}); err != nil || len(out.Candidates) != 1 {
		t.Fatalf("无关条目里的环不应影响独立候选，得 (%+v, %v)", out, err)
	}
}

// identityRouteCase 描述一类与身份无关、应由固定流程统一核对的情况。
type identityRouteCase struct {
	name       string                 // 场景
	candidates []flow.Candidate       // 候选
	base       func(*flow.Resolution) // 对请求的改动，空表示原样
	want       error                  // 固定流程的核对结果
}

// identityRouteCases 汇总与身份无关的情况：候选一个不滤，原因由固定流程给出。
func identityRouteCases() []identityRouteCase {
	m2, m3, m5 := identityActor(2, "M2"), identityActor(3, "M3"), identityActor(5, "M5")
	unauthorized, agent := identitySelf(m2), identityDelegated(m2, m3)
	unauthorized.PrincipalAllowed, agent.AssigneeAllowed = false, false
	expired, store := identityDelegated(m2, m3), identityDelegated(m2, m3)
	expired.Delegation.End, store.Delegation.Scope = identityNow.Add(-time.Minute), []string{"STORE-9"}
	return []identityRouteCase{
		// 对照无候选、委托失效和授权不足。
		{"没有候选", nil, nil, flow.ErrNoApprover},
		{"应办人未获权", []flow.Candidate{unauthorized}, nil, flow.ErrForbidden},
		{"受托人未获权", []flow.Candidate{agent}, nil, flow.ErrForbidden},
		{"代理越店", []flow.Candidate{store}, nil, flow.ErrForbidden},
		{"委托到期", []flow.Candidate{expired}, nil, flow.ErrForbidden},
		{"多人无法消解", []flow.Candidate{identitySelf(m2), identitySelf(m5)}, nil, flow.ErrAmbiguous},
		{"请求无效", []flow.Candidate{identitySelf(m2)}, func(r *flow.Resolution) { r.TenantID = 0 }, flow.ErrInvalid},
	}
}

// 身份无关的情况不在本入口处理：候选全部保留，无人、缺权、代理越店、到期、歧义和请求无效仍由固定流程给出原因。
func TestPERApprovalIdentityLeavesRoutingChecks(t *testing.T) {
	for _, tc := range identityRouteCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := identityBase()
			if tc.base != nil {
				tc.base(&r)
			}
			// 逐一核对平台错误分类。
			r.Candidates = tc.candidates
			out, err := identityCheck(t, r, nil)
			if len(out.Candidates) != len(tc.candidates) || !errors.Is(err, tc.want) {
				t.Fatalf("身份无关的候选应原样保留并交固定流程核对：剩余 %d，核对 %v（望 %v）", len(out.Candidates), err, tc.want)
			}
		})
	}
}

// 过滤只另建候选切片：输入、别名表、原键、身份、授权和委托内容都不改写，输出上的追加也影响不到输入。
func TestPERApprovalIdentityKeepsInputIntact(t *testing.T) {
	owner2, merged, m2, m3 := identityActor(7, "OWNER"), identityActor(8, "NEW"), identityActor(2, "M2"), identityActor(3, "M3")
	r := identityBase()
	r.Candidates = []flow.Candidate{identitySelf(owner2), identitySelf(merged), identityDelegated(m2, m3)}
	out, err := identityCheck(t, r, map[string]string{"OWNER": "NEW"})
	if err != nil || len(out.Candidates) != 1 {
		t.Fatalf("应只滤去经办本人及其合并后的账号，得 (%d, %v)", len(out.Candidates), err)
	}
	// 剩余候选就是输入中原来的那一个值，键和委托内容保持原样。
	if !reflect.DeepEqual(out.Candidates, r.Candidates[2:]) || out.OwnerKey != "OWNER" || out.SubmitterKey != "OWNER" {
		t.Fatalf("原键或候选被改写：%+v", out)
	}
	// 输出追加候选不会写进输入的底层数组。
	out.Candidates = append(out.Candidates, identitySelf(m3))
	if len(r.Candidates) != 3 || !reflect.DeepEqual(r.Candidates[2], identityDelegated(m2, m3)) {
		t.Fatalf("输入的候选被输出改动：%+v", r.Candidates)
	}
}

// identityMember 造一位持审批角色且已获权的成员。
func identityMember(a flow.Actor) flowroute.Member {
	return flowroute.Member{Actor: a, RoleIDs: []uint32{5}, Allowed: true}
}

// identityApproveNode 是冻结规则中按审批角色解析的送审节点。
func identityApproveNode() flow.Node {
	return flow.Node{Code: "submit", Mode: "ROLE", Action: "approve", RoleID: 5}
}

// identityDelegatedRoute 核对经 flowroute.Build 生成的代理候选：受托人是经办合并后的账号时，连同它的本人候选一并回避。
func identityDelegatedRoute(t *testing.T, principal, delegate flow.Actor) {
	t.Helper()
	d := flow.Delegation{TenantID: 1, BookID: 1, BusinessCode: "PER", NodeCode: "submit", Scope: []string{"STORE-1"},
		Principal: principal, Delegate: delegate, Start: identityNow.Add(-time.Hour), End: identityNow.Add(time.Hour), Approved: true}
	// 受托人自己也持审批角色，筛选会同时给出一条代理候选和它的本人候选。
	built, err := flowroute.Build(flowroute.Input{Base: identityBase(), Node: identityApproveNode(),
		Delegations: []flow.Delegation{d}, Members: []flowroute.Member{identityMember(principal), identityMember(delegate)}})
	if err != nil || len(built.Candidates) != 2 {
		t.Fatalf("代理候选筛选不符：(%d, %v)", len(built.Candidates), err)
	}
	out, err := identityCheck(t, built, map[string]string{"OWNER": "NEW"})
	if !errors.Is(err, flow.ErrNoApprover) || len(out.Candidates) != 0 {
		t.Fatalf("代理给合并后的本人账号应回避，得 (%+v, %v)", out.Candidates, err)
	}
}

// 候选来自 flowroute.Build 时同样生效：本人合并后的另一账号被滤去，剩下的独立应办人唯一可指派。
func TestPERApprovalIdentityAfterRouteBuild(t *testing.T) {
	merged, m2 := identityActor(8, "NEW"), identityActor(2, "M2")
	built, err := flowroute.Build(flowroute.Input{Base: identityBase(), Node: identityApproveNode(),
		Members: []flowroute.Member{identityMember(merged), identityMember(m2)}})
	if err != nil || len(built.Candidates) != 2 {
		t.Fatalf("候选筛选不符：(%d, %v)", len(built.Candidates), err)
	}
	out, err := identityCheck(t, built, map[string]string{"OWNER": "NEW"})
	if err != nil || !reflect.DeepEqual(out.Candidates, built.Candidates[1:]) {
		t.Fatalf("合并后的本人账号应被回避，得 (%+v, %v)", out.Candidates, err)
	}
	identityDelegatedRoute(t, m2, merged)
}

// 过滤结果直接作为送审的下一节点依据：固定流程把待办指派给唯一独立的应办人，而不是经办合并后的账号。
func TestPERApprovalIdentityBeforeDecide(t *testing.T) {
	merged, m2 := identityActor(8, "NEW"), identityActor(2, "M2")
	r := identityBase()
	r.Candidates = []flow.Candidate{identitySelf(merged), identitySelf(m2)}
	out, err := identityCheck(t, r, map[string]string{"OWNER": "NEW"})
	if err != nil {
		t.Fatalf("滤去本人合并后的账号后应可唯一指派：%v", err)
	}
	// 提交时使用相同的冻结依据。
	basis := flow.Basis{RuleID: 1, Steps: 1, Digest: strings.Repeat("a", 64), EffectiveAt: identityNow}
	rev := flow.Revision{Number: 1, Version: 1, State: "DRAFT", Owner: identityActor(1, "OWNER")}
	c := flow.Decision{Action: "SUBMIT", Actor: rev.Owner, Authorized: true, Number: 1, ExpectedVersion: 1,
		Complete: true, Preview: basis, Current: basis, Next: out}
	next, err := flow.Decide(rev, c)
	if err != nil || next.State != "PENDING" || next.Assignee != m2 {
		t.Fatalf("送审后的指派不符：(%+v, %v)", next, err)
	}
}
