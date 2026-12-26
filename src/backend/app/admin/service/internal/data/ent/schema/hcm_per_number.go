// 企业号段、永久号主和受理保留数分别保存，历史号码不因退还或用毕重发。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerSeries 保存企业内每家公司的核准号段与受理进度。
type HcmPerSeries struct{ ent.Schema }

// Annotations 映射企业公司号段表。
func (HcmPerSeries) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_series", "企业公司号段")
}

// Fields 核准上限、已发下限与受理序分别记录，避免由当前计数器反推历史。
func (HcmPerSeries) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	// 公司简称和永久号序列独立关联，核准与核号修订均可反查。
	return append(cols,
		hcmText("company_key", "公司键", 64),
		field.String("prefix").NotEmpty().MaxRuneLen(59).SchemaType(hcmVarchar(59)).Comment("大写公司简称"),
		field.Int64("counter_id").Positive().Comment("公司号段独立计数器"),
		field.Int32("verified_max").Range(0, 99999).Comment("已核最大流水"),
		field.Int64("policy_id").Positive().Comment("编号政策"),
		field.Time("checked_at").Comment("核准核对时刻"),
		hcmText("state", "号段状态", 24),
		field.Int64("generation").Positive().Comment("核号代次"),
		field.Int64("check_revision_id").Positive().Comment("核号修订"),
		field.Int32("max_issued").Range(0, 99999).Comment("已发最大流水"),
		field.Int32("last_seq").NonNegative().Default(0).Comment("最后受理序号"),
	)
}

// Indexes 公司、简称及计数器在企业内唯一，政策和核号修订保留反查。
func (HcmPerSeries) Indexes() []ent.Index {
	keys := perTenantRefs("series", "policy_id", "check_revision_id")
	return append(keys,
		index.Fields("tenant_id", "company_key").Unique().StorageKey("ux_per_series_company"),
		index.Fields("tenant_id", "prefix").Unique().StorageKey("ux_per_series_prefix"),
		index.Fields("tenant_id", "counter_id").Unique().StorageKey("ux_per_series_counter"),
	)
}

// HcmPerStaffOwner 永久保存公司工号的首位认领人。
type HcmPerStaffOwner struct{ ent.Schema }

// Annotations 映射历史公司号主表。
func (HcmPerStaffOwner) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_staff_owner", "历史公司号主")
}

// Fields 号主只记录最初归属和认领依据，不随任职变更改写。
func (HcmPerStaffOwner) Fields() []ent.Field {
	cols := perTenantFields()
	// 主体键可先关联待建档人员，后续主号使用关系另行保存。
	return append(cols,
		hcmText("company_key", "公司键", 64),
		hcmText("staff_no", "公司工号", 64),
		hcmText("subject_key", "初次认领主体键", 64),
		hcmText("proof_key", "认领凭据键", 128),
		field.Int64("revision_id").Positive().Comment("认领修订"),
	)
}

// Indexes 同公司工号永久唯一，并可按主体与公司反查原号主。
func (HcmPerStaffOwner) Indexes() []ent.Index {
	keys := perTenantRefs("staff_owner", "revision_id", "proof_key")
	return append(keys,
		index.Fields("tenant_id", "company_key", "staff_no").Unique().StorageKey("ux_per_staff_owner_number"),
		index.Fields("tenant_id", "subject_key", "company_key").StorageKey("ix_per_staff_owner_subject"),
	)
}

// HcmPerNumberHold 按受理顺序保存每单一个数量的预留、退还和用毕历史。
type HcmPerNumberHold struct{ ent.Schema }

// Annotations 映射公司号段保留数表。
func (HcmPerNumberHold) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_number_hold", "公司号段保留数")
}

// Fields 退还原行后换修订重新排队，用毕时关联已经登记的永久号主。
func (HcmPerNumberHold) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	// 受理号文本与唯一受理序分别保存，结束时刻只表示预留已关闭。
	return append(cols,
		field.Int64("case_id").Positive().Comment("人事原单"),
		field.Int64("series_id").Positive().Comment("公司号段"),
		field.Int64("revision_id").Positive().Comment("受理修订"),
		hcmText("accept_no", "唯一受理号", 128),
		field.Time("accepted_at").Comment("受理时刻"),
		field.Int64("accept_seq").Positive().Comment("公司受理序"),
		field.Int64("generation").Positive().Comment("核号代次"),
		hcmText("state", "保留数状态", 24),
		field.Int64("owner_id").Positive().Optional().Nillable().Comment("永久号主"),
		field.Time("ended_at").Optional().Nillable().Comment("预留结束时刻"),
	)
}

// Indexes 未结束预留保持单号段唯一，历史按受理序、修订及队列反查。
func (HcmPerNumberHold) Indexes() []ent.Index {
	keys := perTenantRefs("number_hold", "case_id", "owner_id", "revision_id", "accept_no")
	return append(keys,
		hcmUniqueWhere("ux_per_number_hold_live", "ended_at IS NULL", "tenant_id", "case_id", "series_id"),
		index.Fields("tenant_id", "series_id", "accept_seq").Unique().StorageKey("ux_per_number_hold_sequence"),
		index.Fields("tenant_id", "series_id", "revision_id").Unique().StorageKey("ux_per_number_hold_revision"),
		index.Fields("tenant_id", "series_id", "state", "accepted_at", "accept_seq").StorageKey("ix_per_number_hold_queue"),
	)
}
