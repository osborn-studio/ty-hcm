// 人事原单按企业和账套追踪办理资格，不在登记阶段假造档案编号。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerDocket 保存当前修订的办理和填写上下文。
type HcmPerDocket struct{ ent.Schema }

// Annotations 映射独立的办理记录。
func (HcmPerDocket) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_docket", "人事原单办理记录")
}

// Fields 未建档、未建立工作前只使用登记对象键。
func (HcmPerDocket) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols,
		field.Int64("case_id").Positive().Comment("当前原单"),
		field.Int64("root_case_id").Positive().Comment("最初原单"),
		field.Int64("revision_id").Positive().Comment("当前修订"),
		field.Int64("parent_revision_id").Positive().Optional().Nillable().Comment("父修订"),
		hcmText("kind", "业务类别", 24), hcmText("subject_key", "办理对象键", 64),
	)
	// 同一主体可以在不同公司分别办理，调动时保留另一门店。
	return append(append(cols,
		field.Int64("person_id").Positive().Optional().Nillable().Comment("正式档案"),
		field.Int64("employment_id").Positive().Optional().Nillable().Comment("工作关系"),
		hcmText("company_key", "公司键", 64), hcmPlatform("org_id", "原门店"),
		hcmOptionalPlatform("other_org_id", "另一门店"),
	), perDocketOwner()...)
}

// perDocketOwner 接手、同名候选变更与切换填写人分别升代。
func perDocketOwner() []ent.Field {
	return []ent.Field{
		hcmPlatform("owner_member", "当前经办成员"),
		field.Int64("owner_binding_id").Positive().Comment("经办绑定"),
		field.Int64("owner_epoch").Positive().Default(1).Comment("经办代次"),
		field.Int64("match_epoch").Positive().Default(1).Comment("候选组代次"),
		hcmDate("effective_on", "业务生效日", true),
		hcmText("stage", "当前填写步骤", 24), hcmText("fill_mode", "填写方式", 24),
		// 只存填写资格与受控引用，字段值不在此处复制。
		hcmOptionalText("writer_ref", "实际填写资格", 128),
		field.Int64("fill_epoch").Positive().Comment("填写代次"),
		hcmJSON("allowed_fields", "允许填写字段"),
		hcmText("basis_digest", "依据摘要", 64), hcmJSON("form", "字段版本和受控引用"),
	}
}

// perBookRefs 对每一种关联单独提供企业、账套前缀的反查索引。
func perBookRefs(prefix string, names ...string) []ent.Index {
	keys := hcmBookIndexes()
	for _, name := range names {
		keys = append(keys, index.Fields("tenant_id", "book_id", name).StorageKey("ix_per_"+prefix+"_"+name))
	}
	return keys
}

// Indexes 同一原单只有一个当前办理上下文。
func (HcmPerDocket) Indexes() []ent.Index {
	keys := perBookRefs("docket", "writer_ref", "company_key", "revision_id", "parent_revision_id", "person_id", "employment_id", "org_id", "other_org_id", "owner_member")
	return append(keys,
		index.Fields("tenant_id", "book_id", "case_id").Unique().StorageKey("ux_per_docket_case"),
		index.Fields("tenant_id", "book_id", "kind", "org_id", "effective_on", "id").StorageKey("ix_per_docket_org"),
		index.Fields("tenant_id", "book_id", "root_case_id", "id").StorageKey("ix_per_docket_root"),
		index.Fields("tenant_id", "book_id", "subject_key", "id").StorageKey("ix_per_docket_subject"),
		index.Fields("tenant_id", "book_id", "owner_binding_id", "stage", "id").StorageKey("ix_per_docket_owner"),
	)
}

// HcmPerInvolvement 操作者和实际参与者分列，保留当时的委托关系。
type HcmPerInvolvement struct{ ent.Schema }

// Annotations 映射追加式参与记录。
func (HcmPerInvolvement) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_involvement", "人事原单参与记录")
}

// perCaseActor 记录命令经办人及其代理身份。
func perCaseActor() []ent.Field {
	return append(perActorFields(), field.Int64("reason_ref").Positive().Optional().Nillable().Comment("说明引用"))
}

// perActorFields 共用设计中的记录人五列，说明引用仅按具体业务追加。
func perActorFields() []ent.Field {
	return []ent.Field{
		hcmPlatform("member_id", "经办成员"),
		field.Int64("binding_id").Positive().Comment("经办绑定"),
		hcmText("actor_key", "经办自然人", 64),
		hcmOptionalText("principal_key", "被代理自然人", 64),
		field.Int64("command_id").Positive().Comment("来源命令"),
	}
}

// Fields 原修订、根单与接手代次独立留存，不因当前经办变化而重写。
func (HcmPerInvolvement) Fields() []ent.Field {
	cols := append(hcmBookFields(), perCaseActor()...)
	return append(cols,
		field.Int64("case_id").Positive().Comment("原单"),
		field.Int64("revision_id").Positive().Comment("参与时修订"),
		field.Int64("root_case_id").Positive().Comment("根单"),
		hcmText("role_code", "参与角色", 24),
		// 角色承担者可能与记录人不同。
		field.Int64("role_binding_id").Positive().Comment("参与人绑定"),
		hcmPlatform("role_member_id", "参与成员"),
		hcmText("role_person_key", "参与自然人", 64),
		hcmOptionalText("role_principal_key", "参与人所代理的自然人", 64),
		field.Int64("owner_epoch").Positive().Comment("经办代次"),
		hcmText("basis_digest", "参与依据摘要", 64),
	)
}

// Indexes 每代限一次接手，按原命令、本人或委托人还原历史。
func (HcmPerInvolvement) Indexes() []ent.Index {
	keys := perBookRefs("involve", "role_person_key", "role_principal_key", "actor_key", "principal_key", "case_id", "revision_id", "member_id", "binding_id", "role_member_id", "role_binding_id", "reason_ref")
	return append(keys,
		index.Fields("tenant_id", "book_id", "command_id", "case_id", "role_code", "actor_key").Unique().StorageKey("ux_per_involve_command"),
		hcmUniqueWhere("ux_per_involve_takeover", "role_code = 'TAKEOVER'", "tenant_id", "book_id", "case_id", "owner_epoch"),
		index.Fields("tenant_id", "book_id", "root_case_id", "role_person_key", "role_code").StorageKey("ix_per_involve_role"),
		index.Fields("tenant_id", "book_id", "root_case_id", "role_principal_key", "role_code").StorageKey("ix_per_involve_principal"),
	)
}

// HcmPerExclusion 企业内跨账套的在办冲突槽，每单可占多项。
type HcmPerExclusion struct{ ent.Schema }

// Annotations 映射人事排他事项。
func (HcmPerExclusion) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_exclusion", "人事冲突占用记录")
}

// Fields 只有明确关闭才解除占用，业务区间与关闭时刻分开保存。
func (HcmPerExclusion) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	return append(cols,
		hcmText("subject_key", "办理对象键", 64),
		hcmOptionalText("company_key", "公司键", 64),
		field.Int64("case_id").Positive().Comment("原单"),
		field.Int64("revision_id").Positive().Comment("办理修订"),
		hcmText("kind", "排他类别", 24),
		hcmText("slot_key", "业务冲突键", 64),
		// 无业务期间的事项不伪造边界日。
		hcmDate("from_day", "起始日", true),
		hcmDate("until_day", "首个失效日", true),
		field.Time("closed_at").Optional().Nillable().Comment("解除占用时刻"),
	)
}

// Indexes 解除占用后保留历史，同一企业再次办理可使用原冲突键。
func (HcmPerExclusion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		hcmUniqueWhere("ux_per_exclusion_live", "closed_at IS NULL", "tenant_id", "slot_key"),
		index.Fields("tenant_id", "subject_key", "company_key", "kind").StorageKey("ix_per_exclusion_subject"),
		index.Fields("tenant_id", "case_id", "revision_id").StorageKey("ix_per_exclusion_case"),
		index.Fields("tenant_id", "revision_id").StorageKey("ix_per_exclusion_revision"),
		index.Fields("tenant_id", "company_key").StorageKey("ix_per_exclusion_company"),
	}
}
