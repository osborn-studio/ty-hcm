// 验证组织修订沿用平台稳定编号且包含完整核准及生效事实。
package schema

import "testing"

// TestOrgVersionFields 核对生成前模型所需字段和可空边界。
func TestOrgVersionFields(t *testing.T) {
	row := HcmOrgVersion{}
	nullable := map[string]bool{"parent_id": true, "leader_id": true, "merge_id": true, "valid_until": true, "applied_at": true}
	names := make(map[string]bool)
	for _, f := range row.Fields() {
		d := f.Descriptor()
		if d.Nillable != nullable[d.Name] {
			t.Fatalf("字段 %s 可空性错误", d.Name)
		}
		names[d.Name] = true
	}
	// 授权依据和原始时刻必须可追溯。
	for _, name := range []string{"id", "created_at", "tenant_id", "org_id", "parent_id", "leader_id", "merge_id", "kind", "brand", "name", "code",
		"status", "valid_from", "valid_until", "effective_at", "approval_id", "actor_id", "evidence", "applied_at"} {
		if !names[name] {
			t.Fatalf("缺少字段 %s", name)
		}
	}
	if len(row.Indexes()) < 3 {
		t.Fatal("缺少同日唯一、审批防重复或生效检索索引")
	}
}
