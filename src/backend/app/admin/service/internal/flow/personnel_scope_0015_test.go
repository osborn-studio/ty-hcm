// 跨店与同店的审批路线按真实门店关系决定，不按表单名称一刀切。
package flow

import "testing"

// scopeCase0015 一组节点、业务类别和原店目标店关系。
type scopeCase0015 struct {
	name  string
	kind  string
	cross bool
	nodes []Node
	want  error
	first string
}

// TestPER0015StoreScope 五种业务各验步数和首步，错配路线明确拒绝。
func TestPER0015StoreScope(t *testing.T) {
	one := Node{Code: "approve", Mode: "PERSON", PersonKey: "reviewer", Action: "approve"}
	two := []Node{{Code: "receive", Mode: "PERSON", PersonKey: "reviewer", Action: "receive"}, one}
	for _, tc := range []scopeCase0015{
		{name: "跨店调动", kind: "TRANSFER", cross: true, nodes: two, first: "receive"},
		{name: "同店换岗", kind: "TRANSFER", nodes: []Node{one}, first: "approve"},
		{name: "别店兼岗", kind: "PART_TIME", cross: true, nodes: two, first: "receive"},
		{name: "同店兼岗", kind: "PART_TIME", nodes: []Node{one}, first: "approve"},
		{name: "临时支援", kind: "SECONDMENT", cross: true, nodes: two, first: "receive"},
		{name: "跨店少走接收", kind: "TRANSFER", cross: true, nodes: []Node{one}, want: ErrInvalid},
		{name: "同店多加接收", kind: "PART_TIME", nodes: two, want: ErrInvalid},
	} {
		// 每种业务都用本单冻结的步骤和接收店关系构建真实审批池。
		t.Run(tc.name, func(t *testing.T) {
			p := scopePool0015(tc)
			missing, err := p.checkSubmission()
			expect0015(t, err, tc.want)
			if tc.want == nil && (missing != 0 || p.steps[0].nodeCode != tc.first || p.steps[0].receiving != (tc.first == "receive")) {
				t.Fatalf("首步或步数不符 %+v", p.steps[0])
			}
		})
	}
}

// scopePool0015 按真实类别和门店关系组池，候选身份不变。
func scopePool0015(tc scopeCase0015) *PersonnelPool {
	base := pool0015(singleApproval)
	p := base.base.NewPersonnelPool(base.employee, tc.nodes, tc.kind, tc.cross)
	p.revision = base.revision
	p.revision.Frozen.Steps = int32(len(tc.nodes))
	for i := range tc.nodes {
		source := base.steps[0].sources[0]
		source.generation = 1
		p.Include(int32(i+1), PoolSource{Candidate: source.candidate, Key: source.key, Generation: 1, ViewSet: "originals"})
	}
	return p
}
