// 个人直授核对平台账号、成员、人员绑定、独立作用对象和五维条件。
package schema

import (
	"testing"

	"entgo.io/ent/schema/field"
)

// TestDirectGrantColumns 没有业务角色也可保留完整的直授来源与撤销记录。
func TestDirectGrantColumns(t *testing.T) {
	g := HcmDirectGrant{}
	assertHcmTable(t, g, "hcm_direct_grant", "id")
	for _, key := range []string{"tenant_id", "book_id", "user_id", "membership_id", "binding_id", "assigned_by", "permission_id", "menu_id", "revoked_by", "version"} {
		assertHcmField(t, g, key, field.TypeInt64)
	}
	// 有效时刻与业务日必须独立。
	for _, key := range []string{"created_at", "updated_at", "valid_from", "valid_until", "revoked_at", "date_from", "date_to"} {
		assertHcmField(t, g, key, field.TypeTime)
	}
	for _, key := range []string{"item_id", "object_id", "source_version", "scope_kind", "scope_key", "group_key", "resource_code", "action_code", "flow_action", "node_code", "effect", "reason", "revoke_reason"} {
		assertHcmField(t, g, key, field.TypeString)
	}
	// 策略和权限目录字段沿用角色授权的类型。
	for _, key := range []string{"field_policy", "state_set", "ceiling"} {
		assertHcmField(t, g, key, field.TypeJSON)
	}
	assertHcmField(t, g, "menu_enabled", field.TypeBool)
}

// TestDirectGrantOptional 角色和角色分配不参与此表，个人范围及人员绑定不能缺失。
func TestDirectGrantOptional(t *testing.T) {
	g := HcmDirectGrant{}
	nullable := map[string]bool{"group_key": true, "node_code": true, "flow_action": true, "revoked_at": true, "revoked_by": true, "revoke_reason": true}
	for _, f := range g.Fields() {
		d := f.Descriptor()
		if d.Nillable != nullable[d.Name] || d.Name == "role_id" || d.Name == "assignment_id" || d.Name == "include_children" {
			t.Fatalf("直授字段 %s 或可空性错误", d.Name)
		}
	}
	// 复合业务引用按企业和账套定位，不能限制同一成员授权的并存。
	assertHcmUnique(t, g, "tenant_id", "book_id", "id")
}
