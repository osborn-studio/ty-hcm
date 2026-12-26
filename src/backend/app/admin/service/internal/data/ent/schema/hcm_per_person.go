// 员工与任职的企业身份与账套来源分开存储，人员不依赖平台登录账号。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// perTenantFields 记录企业内唯一的身份，不让经办账套改变唯一性。
func perTenantFields() []ent.Field {
	return append(hcmIdentity(), hcmPlatform("tenant_id", "所属企业"))
}

// perDays 业务日期含起不含止，长期末段不填首个失效日。
func perDays() []ent.Field {
	return []ent.Field{hcmDate("valid_from", "首个生效日", false), hcmDate("valid_until", "首个失效日", true)}
}

// HcmPerPolicy 承载已获批的企业人事规则。
type HcmPerPolicy struct{ ent.Schema }

// Annotations 将人事规则映射到独立表。
func (HcmPerPolicy) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_policy", "人事核准规则")
}

// Fields 使用明确的规则版本与审批证据，禁止用账套切换复制同一规则。
func (HcmPerPolicy) Fields() []ent.Field {
	cols := append(perTenantFields(), perDays()...)
	return append(cols,
		hcmText("kind", "规则类别", 24),
		hcmText("policy_key", "规则号", 64),
		field.Int64("revision_no").Positive().Comment("核准版本"),
		hcmJSON("spec", "已核准的格式及适用条件"),
		hcmText("approval_ref", "核准依据", 128),
		hcmText("digest", "规则版本摘要", 64),
		// 旧版不推定已经双人确认。
		field.Int64("version").Positive().Default(1).Comment("规则状态版本"),
		perOptionalRef("closed_by", "后继政策"),
		hcmDefault("state", "规则核准状态", "LEGACY"),
		perOptionalRef("maker_binding_id", "制单人绑定"),
		perOptionalRef("checker_binding_id", "核准人绑定"),
		field.Time("decision_at").Optional().Nillable().Comment("核准或拒绝时刻"),
		field.Time("voided_at").Optional().Nillable().Comment("作废时刻"),
	)
}

// Indexes 同一企业规则号与版本唯一，外键引用带企业。
func (HcmPerPolicy) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "kind", "policy_key", "revision_no").Unique().StorageKey("ux_hcm_per_policy_version"),
		hcmUniqueWhere("ux_per_policy_requested", "state = 'REQUESTED'", "tenant_id", "kind", "policy_key"),
		index.Fields("tenant_id", "closed_by").StorageKey("ix_per_policy_closed"),
		index.Fields("tenant_id", "maker_binding_id").StorageKey("ix_per_policy_maker"),
		index.Fields("tenant_id", "checker_binding_id").StorageKey("ix_per_policy_checker"),
	}
}

// perOptionalRef 未知的旧引用保持空值，不用零指代已核事实。
func perOptionalRef(name, comment string) ent.Field {
	return field.Int64(name).Positive().Optional().Nillable().Comment(comment)
}

// perOrigin 为跨账套共享的人事记录留存原经办账套及原单修订。
func perOrigin() []ent.Field {
	return []ent.Field{
		field.Int64("origin_book_id").Positive().Comment("原办理账套"),
		field.Int64("revision_id").Positive().Comment("生效依据修订"),
	}
}

// HcmPerPerson 永久人员档案，和平台登录身份独立。
type HcmPerPerson struct{ ent.Schema }

// Annotations 映射人员主档。
func (HcmPerPerson) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_person", "永久人员档案")
}

// Fields 永久人员键和号码不随离职、复聘或合并重用。
func (HcmPerPerson) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	cols = append(cols, perOrigin()...)
	return append(cols,
		field.String("person_key").NotEmpty().MaxRuneLen(64).SchemaType(hcmVarchar(64)).Immutable().Comment("稳定人员键"),
		field.String("person_no").NotEmpty().MaxRuneLen(64).SchemaType(hcmVarchar(64)).Immutable().Comment("永久人员号"),
		hcmText("display_name", "姓名", 120),
		hcmOptionalText("note", "备注", 500),
		hcmText("state", "正常或已合并", 24),
		field.Int64("canonical_id").Positive().Optional().Nillable().Comment("保留人员"),
		hcmText("proof_ref", "人员核验凭证", 128),
	)
}

// Indexes 不以经办账套分割企业身份。
func (HcmPerPerson) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "person_key").Unique().StorageKey("ux_per_person_key"),
		index.Fields("tenant_id", "person_no").Unique().StorageKey("ux_per_person_no"),
		index.Fields("tenant_id", "display_name", "id").StorageKey("ix_per_person_name"),
	}
}

// HcmPerCounter 同一编号域在格式变化后沿用原发号序列。
type HcmPerCounter struct{ ent.Schema }

// Annotations 指定永久号发放序列。
func (HcmPerCounter) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_counter", "人员号码序列")
}

// Fields 锁定一行后才能取下一序号并推进版本。
func (HcmPerCounter) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	return append(cols,
		hcmText("series_key", "序列域", 64),
		field.Int64("next_value").Positive().Comment("下一可用序号"),
		field.Int64("policy_id").Positive().Comment("当前核准规则"),
	)
}

// Indexes 同一企业下不允许跨账套重复开立序列。
func (HcmPerCounter) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "series_key").Unique().StorageKey("ux_per_counter_series"),
	}
}

// HcmPerIdentifier 企业内的工号、核验标识和历史外部号。
type HcmPerIdentifier struct{ ent.Schema }

// Annotations 映射原编号与所属自然人关系。
func (HcmPerIdentifier) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_identifier", "人员号码归属历史")
}

// Fields 保留原编号及对应核验凭证，不覆盖历史归属。
func (HcmPerIdentifier) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	cols = append(cols, perDays()...)
	cols = append(cols, perOrigin()...)
	return append(cols,
		field.Int64("person_id").Positive().Comment("归属人员"),
		hcmText("kind", "编号种类", 24),
		hcmText("namespace", "公司或核验域", 64),
		hcmText("source_key", "号码来源域", 64),
		hcmText("value_key", "文本编号或受控查重标识", 128),
		hcmText("proof_ref", "核准凭证", 128),
		field.Int64("replaced_by").Positive().Optional().Nillable().Comment("更正修订"),
	)
}

// Indexes 按观察日查回企业内的号码来源。
func (HcmPerIdentifier) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "person_id", "kind", "valid_from").StorageKey("ix_per_identifier_owner"),
		index.Fields("tenant_id", "kind", "namespace", "value_key").StorageKey("ix_per_identifier_lookup"),
	}
}

// HcmPerResolution 核验后的身份或号码归属更正，不覆盖原件。
type HcmPerResolution struct{ ent.Schema }

// Annotations 每个原单修订内逐项记录归属及核准依据。
func (HcmPerResolution) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_resolution", "人员身份更正明细")
}

// Fields 原始证据与新证据均用受控引用留存。
func (HcmPerResolution) Fields() []ent.Field {
	return append(hcmBookFields(),
		field.Int64("revision_id").Positive().Immutable().Comment("办理修订"),
		field.Int32("ordinal").Positive().Immutable().Comment("原单项号"),
		hcmText("kind", "更正类型", 24),
		hcmText("target_type", "更正对象类别", 24),
		hcmText("target_key", "更正对象稳定编号", 128),
		field.Int64("old_person_id").Positive().Optional().Nillable().Comment("原归属人员"),
		field.Int64("new_person_id").Positive().Optional().Nillable().Comment("新归属人员"),
		hcmText("before_ref", "原始依据", 128),
		hcmText("after_ref", "新依据", 128),
		hcmText("proof_ref", "复核凭证", 128),
	)
}

// Indexes 按原修订幂等落单，按对象查询更正历史。
func (HcmPerResolution) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "revision_id", "ordinal").Unique().StorageKey("ux_per_resolution_item"),
		index.Fields("tenant_id", "book_id", "target_type", "target_key", "id").StorageKey("ix_per_resolution_target"),
	)
}
