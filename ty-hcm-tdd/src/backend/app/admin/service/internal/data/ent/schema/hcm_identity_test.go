// 身份与授权结构测试。直接检查手写 Ent 模型，不依赖生成目录。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/field"
	"slices"
	"testing"
)

// TestHcmIdentityTables 验证所有身份表及其物理主键映射。
func TestHcmIdentityTables(t *testing.T) {
	assertHcmTable(t, HcmTenantGuard{}, "hcm_tenant_guard", "tenant_id")
	assertHcmTable(t, HcmBook{}, "hcm_book", "id")
	assertHcmTable(t, HcmAccountEpoch{}, "hcm_account_epoch", "user_id")
	assertHcmTable(t, HcmPersonBinding{}, "hcm_person_binding", "id")
	assertHcmTable(t, HcmRoleProfile{}, "hcm_role_profile", "role_id")
	assertHcmTable(t, HcmAssignment{}, "hcm_assignment", "id")
	assertHcmTable(t, HcmGrant{}, "hcm_grant", "id")
	assertHcmTable(t, HcmMemberScope{}, "hcm_member_scope", "id")
	assertHcmTable(t, HcmDelegation{}, "hcm_delegation", "id")
}

// TestHcmIdentityKeys 验证企业与账套的唯一性及同角色绑定。
func TestHcmIdentityKeys(t *testing.T) {
	assertHcmUnique(t, HcmBook{}, "tenant_id", "code")
	assertHcmUnique(t, HcmRoleProfile{}, "tenant_id", "name_key")
	assertHcmUnique(t, HcmAssignment{}, "tenant_id", "book_id", "id", "role_id")
	assertHcmUnique(t, HcmGrant{}, "tenant_id", "book_id", "id", "role_id")
	assertHcmUnique(t, HcmGrant{}, "tenant_id", "book_id", "rule_key", "revision_no")
	assertHcmUnique(t, HcmDelegation{}, "tenant_id", "book_id", "source_key", "source_version")
	assertHcmField(t, HcmDelegation{}, "principal_binding_id", field.TypeInt64)
	assertHcmField(t, HcmDelegation{}, "delegate_binding_id", field.TypeInt64)
	assertHcmField(t, HcmGrant{}, "ceiling", field.TypeJSON)
	assertHcmField(t, HcmMemberScope{}, "date_to", field.TypeTime)
}

// assertHcmTable 校验显式表名、主键列名以及整数宽度。
func assertHcmTable(t *testing.T, model ent.Interface, table, key string) {
	t.Helper()
	id := assertHcmField(t, model, "id", field.TypeInt64)
	if id.StorageKey != key && (id.StorageKey != "" || key != "id") {
		t.Fatalf("%s 主键不符 %q", table, id.StorageKey)
	}
	// 角色等扩展表使用平台原标识，不应依赖序列生成新值。
	for _, a := range model.Annotations() {
		if sql, ok := a.(entsql.Annotation); ok && sql.Table == table {
			return
		}
	}
	t.Fatalf("%T 缺少表 %s", model, table)
}

// assertHcmField 同名列必须满足设计类型。
func assertHcmField(t *testing.T, model ent.Interface, name string, want field.Type) *field.Descriptor {
	t.Helper()
	for _, f := range model.Fields() {
		d := f.Descriptor()
		if d.Name == name && d.Info.Type == want {
			return d
		}
	}
	t.Fatalf("%T 缺少 %s(%s)", model, name, want)
	return nil
}

// assertHcmUnique 确认唯一键内的列及顺序，避免不同权限范围误合并。
func assertHcmUnique(t *testing.T, model ent.Interface, cols ...string) {
	t.Helper()
	for _, i := range model.Indexes() {
		d := i.Descriptor()
		if d.Unique && slices.Equal(d.Fields, cols) {
			return
		}
	}
	t.Fatalf("%T 缺少唯一键 %v", model, cols)
}
