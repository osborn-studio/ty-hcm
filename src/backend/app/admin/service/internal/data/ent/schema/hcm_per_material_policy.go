// 资料政策、责任人和暂缓历史。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerStewardship 保存资料责任人任期。
type HcmPerStewardship struct{ ent.Schema }

// Annotations 规定资料责任人任期的物理表名。
func (HcmPerStewardship) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_stewardship", "资料责任人任期")
}

// Fields 定义资料责任人任期的归属和业务字段。
func (HcmPerStewardship) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmText("company_key", "所属公司", 64), hcmPlatform("member_id", "成员"),
		field.Int64("binding_id").Positive().Comment("绑定"), hcmText("actor_key", "指定自然人", 64),
		field.Int64("start_command_id").Positive().Comment("指定命令"), field.Int64("end_command_id").Positive().Optional().Nillable().Comment("撤销命令"),
		field.Time("ended_at").Optional().Nillable().Comment("结束时刻"),
	)
}

// Indexes 约束资料责任人任期的业务键并支持关联反查。
func (HcmPerStewardship) Indexes() []ent.Index {
	keys := perTenantRefs("stewardship", "company_key", "member_id", "binding_id", "actor_key", "start_command_id", "end_command_id")
	return append(keys,
		hcmUniqueWhere("ux_per_stewardship_active", "ended_at IS NULL", "tenant_id", "company_key", "actor_key"),
	)
}

// HcmPerFieldPolicy 保存资料权限版本。
type HcmPerFieldPolicy struct{ ent.Schema }

// Annotations 规定资料权限版本的物理表名。
func (HcmPerFieldPolicy) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_field_policy", "资料权限版本")
}

// Fields 定义资料权限版本的归属和业务字段。
func (HcmPerFieldPolicy) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, perCaseActor()...)
	return append(cols,
		hcmText("company_key", "所属公司", 64), hcmOptionalPlatform("org_id", "适用门店"),
		field.Int64("edition").Positive().Comment("策略版号"), hcmText("mode", "设置方式", 24),
		hcmJSON("matrix", "职责与字段权限"), field.Time("ended_at").Optional().Nillable().Comment("结束时刻"),
	)
}

// Indexes 约束资料权限版本的业务键并支持关联反查。
func (HcmPerFieldPolicy) Indexes() []ent.Index {
	keys := perTenantRefs("field_policy", "org_id", "member_id", "binding_id", "actor_key", "principal_key", "command_id", "reason_ref", "company_key")
	return append(keys,
		hcmUniqueWhere("ux_per_field_policy_company", "org_id IS NULL", "tenant_id", "company_key", "edition"),
		hcmUniqueWhere("ux_per_field_policy_branch", "org_id IS NOT NULL", "tenant_id", "company_key", "org_id", "edition"),
		hcmUniqueWhere("ux_per_field_policy_current_company", "org_id IS NULL AND ended_at IS NULL", "tenant_id", "company_key"),
		hcmUniqueWhere("ux_per_field_policy_current_branch", "org_id IS NOT NULL AND ended_at IS NULL", "tenant_id", "company_key", "org_id"),
	)
}

// HcmPerHold 保存逐项暂缓记录。
type HcmPerHold struct{ ent.Schema }

// Annotations 规定逐项暂缓记录的物理表名。
func (HcmPerHold) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_hold", "逐项暂缓记录")
}

// Fields 定义逐项暂缓记录的归属和业务字段。
func (HcmPerHold) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("retention_id").Positive().Comment("用途编号"), field.Int64("followup_id").Positive().Comment("跟进编号"),
		field.Int64("prior_id").Positive().Optional().Nillable().Comment("前次暂缓"), hcmText("reason_code", "原因类别", 24),
		field.Time("ended_at").Optional().Nillable().Comment("结束时刻"),
	)
}

// Indexes 约束逐项暂缓记录的业务键并支持关联反查。
func (HcmPerHold) Indexes() []ent.Index {
	keys := perTenantRefs("hold", "prior_id")
	return append(keys,
		index.Fields("tenant_id", "retention_id", "followup_id").Unique().StorageKey("ux_per_hold_item"),
		index.Fields("tenant_id", "followup_id", "ended_at").StorageKey("ix_per_hold_follow"),
	)
}

// HcmPerNote 保存任职备注版本。
type HcmPerNote struct{ ent.Schema }

// Annotations 规定任职备注版本的物理表名。
func (HcmPerNote) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_note", "任职备注版本")
}

// Fields 定义任职备注版本的归属和业务字段。
func (HcmPerNote) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, perActorFields()...)
	return append(cols,
		field.Int64("employment_id").Positive().Comment("工作关系"), field.Int64("edition").Positive().Comment("版本"),
		field.Int64("secret_id").Positive().Optional().Nillable().Comment("内容密文"), field.Bool("cleared").Default(false).Comment("是否清空"),
	)
}

// Indexes 约束任职备注版本的业务键并支持关联反查。
func (HcmPerNote) Indexes() []ent.Index {
	keys := perTenantRefs("note", "secret_id", "member_id", "binding_id", "actor_key", "principal_key", "command_id")
	return append(keys,
		index.Fields("tenant_id", "employment_id", "edition").Unique().StorageKey("ux_per_note_edition"),
		index.Fields("tenant_id", "employment_id", "created_at").StorageKey("ix_per_note_history"),
	)
}
