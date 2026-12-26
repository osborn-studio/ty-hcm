// 企业身份、角色授权和范围有效期。
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmTenantGuard 企业配置并发控制。
type HcmTenantGuard struct{ ent.Schema }

// Annotations 指定企业配置并发控制的物理表。
func (HcmTenantGuard) Annotations() []schema.Annotation {
	return hcmTable("hcm_tenant_guard", "企业配置并发控制")
}

// Fields 定义企业配置并发控制的列。
func (HcmTenantGuard) Fields() []ent.Field {
	cols := []ent.Field{hcmPlatformKey("tenant_id", "企业配置并发控制对应的平台标识")}
	cols = append(cols, hcmVersioned()...)
	return cols
}

// HcmBook 账套上下文。
type HcmBook struct{ ent.Schema }

// Annotations 指定账套上下文的物理表。
func (HcmBook) Annotations() []schema.Annotation {
	return hcmTable("hcm_book", "账套上下文")
}

// Fields 定义账套上下文的列。
func (HcmBook) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmText("code", "企业内账套编号", 64),
		hcmText("name", "展示名", 120),
		hcmDefault("status", "账套状态", "DISABLED"),
		hcmText("time_zone", "业务时区", 64),
	)
}

// Indexes 保证账套上下文唯一性并支持范围检索。
func (HcmBook) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "code").Unique().StorageKey("ux_hcm_book_1"),
		index.Fields("tenant_id", "status", "id").StorageKey("ix_hcm_book_2"),
	}
}

// HcmAccountEpoch 账号失效版本。
type HcmAccountEpoch struct{ ent.Schema }

// Annotations 指定账号失效版本的物理表。
func (HcmAccountEpoch) Annotations() []schema.Annotation {
	return hcmTable("hcm_account_epoch", "账号失效版本")
}

// Fields 定义账号失效版本的列。
func (HcmAccountEpoch) Fields() []ent.Field {
	cols := []ent.Field{hcmPlatformKey("user_id", "账号失效版本对应的平台标识")}
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Time("invalidated_at").Optional().Nillable().Comment("最近失效时刻"),
		// 每次新增独立构造空数组，旧式 SQL 插入也使用相同数据库默认值。
		field.JSON("stop_sources", json.RawMessage{}).Default(func() json.RawMessage { return json.RawMessage("[]") }).
			Annotations(entsql.DefaultExpr("'[]'")).Comment("账号停止来源历史"),
	)
}

// HcmPersonBinding 账号与自然人关联历史。
type HcmPersonBinding struct{ ent.Schema }

// Annotations 指定账号与自然人关联历史的物理表。
func (HcmPersonBinding) Annotations() []schema.Annotation {
	return hcmTable("hcm_person_binding", "账号与自然人关联历史")
}

// Fields 定义账号与自然人关联历史的列。
func (HcmPersonBinding) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmPlatform("user_id", "账号标识"),
		hcmText("person_key", "可信自然人键", 64),
		hcmMoment("bound_at", "关联时刻"),
		field.Time("ended_at").Optional().Nillable().Comment("结束时刻"),
		hcmText("evidence_ref", "核验记录引用", 64),
	)
}

// Indexes 保证账号与自然人关联历史唯一性并支持范围检索。
func (HcmPersonBinding) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "bound_at").StorageKey("ix_hcm_person_binding_1"),
		index.Fields("person_key", "user_id").StorageKey("ix_hcm_person_binding_2"),
		hcmUniqueWhere("ux_hcm_binding_current", "ended_at IS NULL", "user_id"),
	}
}

// HcmRoleProfile 企业角色扩展。
type HcmRoleProfile struct{ ent.Schema }

// Annotations 指定企业角色扩展的物理表。
func (HcmRoleProfile) Annotations() []schema.Annotation {
	return hcmTable("hcm_role_profile", "企业角色扩展")
}

// Fields 定义企业角色扩展的列。
func (HcmRoleProfile) Fields() []ent.Field {
	cols := []ent.Field{hcmPlatformKey("role_id", "企业角色扩展对应的平台标识")}
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Text("name_key").NotEmpty().Comment("规范化角色名"),
		hcmDefault("kind", "角色类型", "CUSTOM"),
		hcmDefault("state", "生命周期", "DRAFT"),
		field.Time("archived_at").Optional().Nillable().Comment("归档时间"),
	)
}

// Indexes 保证企业角色扩展唯一性并支持范围检索。
func (HcmRoleProfile) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique().StorageKey("ux_hcm_role_profile_1"),
		index.Fields("tenant_id", "name_key").Unique().StorageKey("ux_hcm_role_profile_2"),
		index.Fields("tenant_id", "state", "id").StorageKey("ix_hcm_role_profile_3"),
	}
}

// HcmAssignment 成员角色分配。
type HcmAssignment struct{ ent.Schema }

// Annotations 指定成员角色分配的物理表。
func (HcmAssignment) Annotations() []schema.Annotation {
	return hcmTable("hcm_assignment", "成员角色分配")
}

// Fields 定义成员角色分配的列。
func (HcmAssignment) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	return append(cols,
		hcmPlatform("membership_id", "企业成员标识"),
		hcmPlatform("role_id", "平台角色标识"),
		field.Int64("binding_id").Positive().Optional().Nillable().Comment("分配时的身份关联"),
		hcmPlatform("assigned_by", "分配人账号"),
		hcmText("reason", "分配依据", 500),
	)
}

// Indexes 保证成员角色分配唯一性并支持范围检索。
func (HcmAssignment) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "id", "role_id").Unique().StorageKey("ux_hcm_assignment_1"),
		index.Fields("tenant_id", "book_id", "membership_id", "role_id", "valid_from").StorageKey("ix_hcm_assignment_2"),
		index.Fields("tenant_id", "role_id", "valid_until").StorageKey("ix_hcm_assignment_3"),
		index.Fields("binding_id").StorageKey("ix_hcm_assignment_4"),
	)
}

// HcmGrant 单项角色授权与范围上限。
type HcmGrant struct{ ent.Schema }

// Annotations 指定单项角色授权与范围上限的物理表。
func (HcmGrant) Annotations() []schema.Annotation {
	return hcmTable("hcm_grant", "单项角色授权与范围上限")
}

// Fields 定义单项角色授权与范围上限的列。
func (HcmGrant) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	return append(cols, hcmGrantColumns()...)
}

// hcmGrantColumns 单项角色授权与范围上限业务字段。
func hcmGrantColumns() []ent.Field {
	cols := []ent.Field{}
	cols = append(cols,
		hcmPlatform("role_id", "角色标识"),
		hcmText("rule_key", "稳定规则编号", 64),
		field.Int32("revision_no").Positive().Default(1).Comment("授权修订号"),
		hcmPlatform("permission_id", "权限目录标识"),
		hcmPlatform("menu_id", "菜单标识"),
		field.Bool("menu_enabled").Default(false).Comment("允许入口"),
		hcmText("effect", "允许或拒绝", 24),
	)
	return append(cols, hcmGrantDetails()...)
}

// hcmGrantDetails 原子动作及适用条件。
func hcmGrantDetails() []ent.Field {
	return []ent.Field{
		hcmText("resource_code", "业务资源", 64),
		hcmText("action_code", "原子动作", 64),
		hcmJSON("field_policy", "字段用途"),
		hcmJSON("state_set", "适用状态"),
		hcmOptionalText("flow_action", "流程动作", 64),
		hcmOptionalText("node_code", "限定节点", 64),
		hcmJSON("ceiling", "适用对象上限"),
		// 单项角色授权与范围上限的其余属性。
		hcmText("reason", "授权依据", 500),
	}
}

// Indexes 保证单项角色授权与范围上限唯一性并支持范围检索。
func (HcmGrant) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "id", "role_id").Unique().StorageKey("ux_hcm_grant_1"),
		index.Fields("tenant_id", "book_id", "rule_key", "revision_no").Unique().StorageKey("ux_hcm_grant_2"),
		index.Fields("tenant_id", "book_id", "role_id", "action_code", "valid_from").StorageKey("ix_hcm_grant_3"),
		index.Fields("tenant_id", "book_id", "permission_id", "effect").StorageKey("ix_hcm_grant_4"),
		index.Fields("tenant_id", "role_id").StorageKey("ix_hcm_grant_5"),
	)
}

// HcmMemberScope 成员分项数据范围。
type HcmMemberScope struct{ ent.Schema }

// Annotations 指定成员分项数据范围的物理表。
func (HcmMemberScope) Annotations() []schema.Annotation {
	return hcmTable("hcm_member_scope", "成员分项数据范围")
}

// Fields 定义成员分项数据范围的列。
func (HcmMemberScope) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	return append(cols,
		field.Int64("assignment_id").Positive().Comment("成员角色分配"),
		field.Int64("grant_id").Positive().Comment("授权修订"),
		hcmPlatform("role_id", "双方共有的角色"),
		hcmText("scope_kind", "范围类型", 24),
		hcmText("scope_key", "稳定范围键", 64),
		field.Bool("include_children").Default(false).Comment("包含下级"),
		hcmOptionalText("group_key", "工资组约束", 64),
		// 成员分项数据范围的其余属性。
		hcmText("source_version", "关系版本", 64),
		hcmText("reason", "配置依据", 500),
		hcmDate("date_from", "首个业务日", false),
		hcmDate("date_to", "末个业务日", false),
	)
}

// Indexes 保证成员分项数据范围唯一性并支持范围检索。
func (HcmMemberScope) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "assignment_id", "grant_id", "valid_until").StorageKey("ix_hcm_member_scope_1"),
		index.Fields("tenant_id", "book_id", "scope_kind", "scope_key", "date_from", "date_to").StorageKey("ix_hcm_member_scope_2"),
		index.Fields("tenant_id", "book_id", "assignment_id", "role_id").StorageKey("ix_hcm_member_scope_3"),
		index.Fields("tenant_id", "book_id", "grant_id", "role_id").StorageKey("ix_hcm_member_scope_4"),
	)
}

// HcmDelegation 已核准的委托事实。
type HcmDelegation struct{ ent.Schema }

// Annotations 指定已核准的委托事实的物理表。
func (HcmDelegation) Annotations() []schema.Annotation {
	return hcmTable("hcm_delegation", "已核准的委托事实")
}

// Fields 定义已核准的委托事实的列。
func (HcmDelegation) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	return append(cols,
		hcmPlatform("principal_member_id", "委托成员"),
		hcmPlatform("delegate_member_id", "受托成员"),
		field.Int64("principal_binding_id").Positive().Comment("审批时委托人绑定"),
		field.Int64("delegate_binding_id").Positive().Comment("审批时受托人绑定"),
		hcmText("business_code", "委托事项", 64),
		hcmText("node_code", "委托节点", 64),
		hcmJSON("scope_spec", "委托范围"),
		// 已核准的委托事实的其余属性。
		hcmText("source_key", "来源标识", 64),
		hcmText("source_version", "来源版本", 64),
		hcmText("approved_ref", "批准依据", 64),
	)
}

// Indexes 保证已核准的委托事实唯一性并支持范围检索。
func (HcmDelegation) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "source_key", "source_version").Unique().StorageKey("ux_hcm_delegation_1"),
		index.Fields("tenant_id", "book_id", "principal_member_id", "business_code", "valid_until").StorageKey("ix_hcm_delegation_2"),
		index.Fields("tenant_id", "book_id", "delegate_member_id", "valid_until").StorageKey("ix_hcm_delegation_3"),
		index.Fields("principal_binding_id").StorageKey("ix_hcm_delegation_4"),
		index.Fields("delegate_binding_id").StorageKey("ix_hcm_delegation_5"),
	)
}
