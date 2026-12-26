// 报到和工作的稳定事项保留全部版本，投递重试沿用同一业务指令。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerFollowup 保存按日或无日的明细和每次更正。
type HcmPerFollowup struct{ ent.Schema }

// Annotations 指定企业事项所在的业务账套。
func (HcmPerFollowup) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_followup", "报到与工作跟进事项")
}

// Fields 稳定来源与交接指令分开，无工作时按报到追溯。
func (HcmPerFollowup) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols, perFollowupOrigin()...)
	// 人工办理可以没有投递或交接。
	return append(cols,
		perOptionalRef("handoff_id", "本版工作交接"),
		field.Time("superseded_at").Optional().Nillable().Comment("被更正时刻"),
		perOptionalRef("arrival_id", "实到记录"),
		perOptionalRef("employment_id", "真实雇佣"),
		hcmText("kind", "跟进类别", 24), hcmText("item_key", "稳定明细键", 64),
		hcmPlatform("owner_member", "责任成员"), hcmText("proof_ref", "依据引用", 128),
		perOptionalRef("prior_id", "上一版事项"), hcmText("status", "核实及承接状态", 24),
		field.Time("accepted_at").Optional().Nillable().Comment("承接时间"),
		field.Time("closed_at").Optional().Nillable().Comment("办结时间"),
		perOptionalRef("reason_ref", "受控说明"))
}

// perFollowupOrigin 期间取当地日，不用月末代表无日明细。
func perFollowupOrigin() []ent.Field {
	return []ent.Field{
		field.Int64("case_id").Positive().Comment("原单"),
		field.Int64("revision_id").Positive().Comment("工作或报到的真实修订"),
		hcmText("episode_key", "报到或工作键", 64),
		hcmText("company_key", "公司键", 64), hcmText("subject_key", "对象键", 64),
		hcmDate("from_day", "起始日", true), hcmDate("until_day", "首个失效日", true),
		field.Int64("edition").Positive().Comment("明细版本"),
		hcmText("routing", "人工、报到或工作投递", 24),
		hcmText("origin_line_key", "真实来源行", 128),
		hcmOptionalText("correction_key", "核准更正凭据", 64),
	}
}

// Indexes 企业内只能接续一次，按账套检索负责人和来源。
func (HcmPerFollowup) Indexes() []ent.Index {
	keys := perBookRefs("followup", "case_id", "revision_id", "arrival_id", "employment_id", "reason_ref",
		"handoff_id", "prior_id", "proof_ref", "subject_key", "origin_line_key", "correction_key", "item_key")
	keys = append(keys, perFollowupVersionKeys()...)
	return append(keys,
		hcmUniqueWhere("ux_per_followup_prior", "prior_id IS NOT NULL", "tenant_id", "prior_id"),
		hcmUniqueWhere("ux_per_followup_handoff", "handoff_id IS NOT NULL", "tenant_id", "handoff_id"),
		index.Fields("tenant_id", "book_id", "owner_member", "status", "id").StorageKey("ix_per_followup_owner"),
		index.Fields("tenant_id", "book_id", "company_key", "subject_key", "origin_line_key", "from_day").StorageKey("ix_per_followup_origin"))
}

// perFollowupVersionKeys 用两组条件键覆盖有日和无日，避免空日期绕过唯一性。
func perFollowupVersionKeys() []ent.Index {
	return []ent.Index{
		hcmUniqueWhere("ux_per_followup_day", "from_day IS NOT NULL",
			"tenant_id", "episode_key", "kind", "item_key", "from_day", "edition"),
		hcmUniqueWhere("ux_per_followup_none", "from_day IS NULL",
			"tenant_id", "episode_key", "kind", "item_key", "edition"),
		// 更正凭据去重不依赖版本号。
		hcmUniqueWhere("ux_per_followup_day_correction", "correction_key IS NOT NULL AND from_day IS NOT NULL",
			"tenant_id", "episode_key", "kind", "item_key", "from_day", "correction_key"),
		hcmUniqueWhere("ux_per_followup_none_correction", "correction_key IS NOT NULL AND from_day IS NULL",
			"tenant_id", "episode_key", "kind", "item_key", "correction_key"),
	}
}

// HcmPerDelivery 存交接与其他指令的受控引用，不存原始载荷。
type HcmPerDelivery struct{ ent.Schema }

// Annotations 指定投递表。
func (HcmPerDelivery) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_delivery", "人事投递与回执")
}

// Fields 保留命令、稳定业务键及每项回执，租约到期后不另起指令。
func (HcmPerDelivery) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		perOptionalRef("revision_id", "业务修订"),
		field.Int64("command_id").Positive().Comment("原始命令"),
		hcmText("instruction_key", "稳定指令号", 128),
		perOptionalRef("followup_id", "关联事项"),
		hcmOptionalText("receipt_key", "下游逐项回执键", 128),
		hcmText("kind", "投递类别", 24), hcmText("target_ref", "目标引用", 128),
		hcmText("payload_digest", "载荷摘要", 64), hcmText("state", "投递状态", 24),
		// 租约与回执彼此独立。
		field.Int32("attempt").NonNegative().Default(0).Comment("已尝试次数"),
		field.Time("lease_until").Optional().Nillable().Comment("租约截止"),
		field.Time("next_at").Comment("下次办理时刻"),
		hcmOptionalText("receipt_ref", "下游回执引用", 128))
}

// Indexes 同一事项只有一条交接投递，同一目标回执也不能跨账复用。
func (HcmPerDelivery) Indexes() []ent.Index {
	keys := perBookRefs("delivery", "revision_id", "command_id", "receipt_ref", "followup_id", "receipt_key")
	return append(keys,
		index.Fields("tenant_id", "kind", "instruction_key").Unique().StorageKey("ux_per_delivery_instruction"),
		hcmUniqueWhere("ux_per_delivery_followup", "kind = 'HANDOFF'", "tenant_id", "followup_id"),
		hcmUniqueWhere("ux_per_delivery_receipt", "receipt_key IS NOT NULL", "tenant_id", "target_ref", "receipt_key"),
		index.Fields("tenant_id", "book_id", "state", "next_at", "id").StorageKey("ix_per_delivery_queue"))
}
