// 个人直授独立保存五维授权来源，不创建角色或角色分配。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmDirectGrant 一笔授权仅覆盖一个明确对象，独立保留允许、拒绝和撤销证据。
type HcmDirectGrant struct{ ent.Schema }

// Annotations 指定直授表物理名。
func (HcmDirectGrant) Annotations() []schema.Annotation {
	return hcmTable("hcm_direct_grant", "成员个人直授与独立适用范围")
}

// Fields 原账套与人员身份绑定，授权时刻和业务日期独立保存。
func (HcmDirectGrant) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	cols = append(cols,
		hcmPlatform("user_id", "获授账号"),
		hcmPlatform("membership_id", "获授企业成员"),
		field.Int64("binding_id").Positive().Comment("直授时账号与自然人关联"),
		hcmPlatform("assigned_by", "授权人账号"),
		hcmOptionalPlatform("revoked_by", "撤销人账号"),
		hcmOptionalText("revoke_reason", "撤销依据", 500),
	)
	// 复用已有角色授权的动作、状态、字段、流程、范围上限和依据结构。
	cols = append(cols, hcmDirectTarget()...)
	return append(cols, hcmGrantDetails()...)
}

// hcmDirectTarget 核准目录版本和对象应与本人一条完整的授权对应。
func hcmDirectTarget() []ent.Field {
	return []ent.Field{
		hcmText("item_id", "核准业务项编号", 64),
		hcmText("object_id", "核准对象编号", 64),
		hcmText("source_version", "核准目录版本", 64),
		hcmText("scope_kind", "范围类型", 24),
		hcmText("scope_key", "固定范围键", 64),
		hcmOptionalText("group_key", "工资组约束", 64),
		hcmDate("date_from", "首个适用业务日", false),
		hcmDate("date_to", "末个适用业务日", false),
		// 入口及动作引用原平台权限目录。
		hcmPlatform("permission_id", "原平台权限编号"),
		hcmPlatform("menu_id", "原平台菜单编号"),
		field.Bool("menu_enabled").Default(false).Comment("允许入口"),
		hcmText("effect", "允许或拒绝", 24),
	}
}

// Indexes 支持账号准入、成员授权查询、组织变化收回和换绑失效。
func (HcmDirectGrant) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "user_id", "valid_until").StorageKey("ix_hcm_direct_user"),
		index.Fields("tenant_id", "book_id", "membership_id", "valid_until").StorageKey("ix_hcm_direct_member"),
		index.Fields("tenant_id", "scope_kind", "scope_key", "valid_until").StorageKey("ix_hcm_direct_scope"),
		index.Fields("binding_id", "user_id").StorageKey("ix_hcm_direct_binding"),
	)
}
