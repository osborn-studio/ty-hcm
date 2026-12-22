// 数据边界不能把未知字段或流程用途解释为无条件的数据范围。
package scopeproof

import "testing"

// TestUnsupportedShape B0 仅接受当前写入端定义的无状态事项形态。
func TestUnsupportedShape(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"字段限制":  func(f *fixture) { f.db.HcmGrant.Update().SetFieldPolicy([]byte(`{"salary":"masked"}`)).ExecX(f.ctx) },
		"审批节点":  func(f *fixture) { f.db.HcmGrant.Update().SetFlowAction("REVIEW").ExecX(f.ctx) },
		"状态限制":  func(f *fixture) { f.db.HcmGrant.Update().SetStateSet([]byte(`["DRAFT"]`)).ExecX(f.ctx) },
		"无状态集合": func(f *fixture) { f.db.HcmGrant.Update().SetStateSet([]byte(`[]`)).ExecX(f.ctx) },
	} {
		t.Run(name, func(t *testing.T) { f := withScope(t); change(f); f.expect(0) })
	}
}

// TestMissingClient 存储不可用必须上报，不能解释为用户没有分配。
func TestMissingClient(t *testing.T) {
	if rows, err := Current(t.Context(), nil, Key{}); err == nil || len(rows) > 0 {
		t.Fatal("依赖故障被隐藏")
	}
}
