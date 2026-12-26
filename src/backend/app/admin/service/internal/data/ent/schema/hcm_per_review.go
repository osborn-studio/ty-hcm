// 人事核查、多人待办池及逐版证据的兼容存储定义。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerReview 保存候选核查、双人复核及逐代结论。
type HcmPerReview struct{ ent.Schema }

// Annotations 指定人事核查的物理表。
func (HcmPerReview) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_review", "人事核查记录")
}

// Fields 使用企业账套、版本、记录人和独立复核人列。
func (HcmPerReview) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols, perCaseActor()...)
	cols = append(cols, perReviewColumns()...)
	cols = append(cols, perReviewChecker()...)
	return append(cols, field.Time("decided_at").Optional().Nillable().Comment("结论时刻"))
}

// perReviewColumns 逐列保存核查对象、候选组代及可空结论。
func perReviewColumns() []ent.Field {
	return []ent.Field{
		field.Int64("revision_id").Positive().Comment("核查修订"),
		hcmText("kind", "核查类别", 24), hcmText("object_key", "核查对象或字段", 128),
		field.Int64("candidate_id").Positive().Optional().Nillable().Comment("候选人员"),
		field.Int64("match_epoch").Positive().Optional().Nillable().Comment("同名候选组代次"),
		hcmOptionalText("set_digest", "候选集合摘要", 64),
		hcmOptionalText("photo_state", "照片核验状态", 24),
		// 留存核验材料和本次分派结论。
		field.Int64("proof_id").Positive().Optional().Nillable().Comment("核查证据"),
		hcmText("basis_digest", "核查依据摘要", 64),
		field.Int32("generation").Comment("核查代次"),
		hcmOptionalText("verdict", "核查结论", 24), hcmOptionalText("source_key", "核查来源", 128),
		hcmText("state", "核查状态", 24),
	}
}

// perReviewChecker 未处理时复核人五列全空，处理时由行为约束要求全填。
func perReviewChecker() []ent.Field {
	return []ent.Field{
		hcmOptionalPlatform("check_member_id", "复核成员"),
		field.Int64("check_binding_id").Positive().Optional().Nillable().Comment("复核绑定"),
		hcmOptionalText("check_actor_key", "复核自然人", 64),
		hcmOptionalText("check_principal_key", "复核被代理人", 64),
		field.Int64("check_command_id").Positive().Optional().Nillable().Comment("复核命令"),
	}
}

// Indexes 保留核查对象唯一、工作队列、同名候选及全部关联反查。
func (HcmPerReview) Indexes() []ent.Index {
	keys := perBookRefs("review", "revision_id", "candidate_id", "proof_id", "member_id", "binding_id",
		"actor_key", "principal_key", "command_id", "reason_ref", "source_key", "check_member_id",
		"check_binding_id", "check_actor_key", "check_principal_key", "check_command_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "revision_id", "kind", "object_key", "generation").Unique().StorageKey("ux_per_review_object"),
		index.Fields("tenant_id", "book_id", "state", "kind", "id").StorageKey("ix_per_review_state"),
		index.Fields("tenant_id", "book_id", "revision_id", "match_epoch", "candidate_id").StorageKey("ix_per_review_name"),
		hcmUniqueWhere("ux_per_review_name_live", "kind = 'NAME' AND state <> 'INVALID'", "tenant_id", "book_id", "revision_id", "candidate_id"),
	)
}

// HcmPerTaskPool 保存按目标代次分配的本人或代理待办。
type HcmPerTaskPool struct{ ent.Schema }

// Annotations 指定多人待办池的物理表。
func (HcmPerTaskPool) Annotations() []schema.Annotation {
	return append(hcmTable("hcm_per_task_pool", "人事多人待办池"),
		entsql.Checks(map[string]string{"ck_per_pool_target": "CASE WHEN task_id IS NULL THEN review_id IS NOT NULL ELSE review_id IS NULL END"}))
}

// Fields 使用企业账套和版本列，不合并任务与核查目标。
func (HcmPerTaskPool) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols, perTaskPoolColumns()...)
}

// perTaskPoolColumns 两个目标均可空，数据库要求恰好有一个目标。
func perTaskPoolColumns() []ent.Field {
	return []ent.Field{
		field.Int64("task_id").Positive().Optional().Nillable().Comment("目标任务"),
		field.Int64("review_id").Positive().Optional().Nillable().Comment("目标核查"),
		field.Int32("generation").Comment("目标代次"),
		hcmPlatform("member_id", "应办成员"), field.Int64("binding_id").Positive().Comment("应办绑定"),
		hcmText("actor_key", "应办自然人", 64), hcmOptionalText("principal_key", "被代理自然人", 64),
		hcmText("source_key", "直接或委托来源", 128), hcmText("basis_digest", "分派依据摘要", 64),
		field.Time("closed_at").Optional().Nillable().Comment("待办关闭时刻"),
	}
}

// Indexes 分别保证任务和核查目标的分派唯一，并支持成员关闭状态反查。
func (HcmPerTaskPool) Indexes() []ent.Index {
	keys := perBookRefs("pool", "task_id", "review_id", "member_id", "binding_id", "actor_key", "principal_key", "source_key")
	return append(keys,
		hcmUniqueWhere("ux_per_pool_task", "task_id IS NOT NULL", "tenant_id", "book_id", "task_id", "generation", "member_id", "binding_id", "source_key"),
		hcmUniqueWhere("ux_per_pool_review", "review_id IS NOT NULL", "tenant_id", "book_id", "review_id", "generation", "member_id", "binding_id", "source_key"),
		index.Fields("tenant_id", "book_id", "member_id", "closed_at").StorageKey("ix_per_pool_member"),
	)
}

// HcmPerEvidence 保存逐版本追加的本人确认、核验和处置证据。
type HcmPerEvidence struct{ ent.Schema }

// Annotations 指定逐版证据的物理表。
func (HcmPerEvidence) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_evidence", "人事逐版证据")
}

// Fields 使用企业账套公共列和记录人，不增加版本或更新时间。
func (HcmPerEvidence) Fields() []ent.Field {
	cols := append(hcmBookFields(), perCaseActor()...)
	return append(cols, perEvidenceColumns()...)
}

// perEvidenceColumns 保存事件、依据摘要及可空交接和处置关联。
func perEvidenceColumns() []ent.Field {
	return []ent.Field{
		field.Int64("revision_id").Positive().Comment("证据修订"),
		hcmText("event_key", "证据事件键", 64), field.Int64("edition").Positive().Comment("事件版本"),
		hcmJSON("basis", "受控证据依据"), hcmText("digest", "证据摘要", 64),
		field.Int64("followup_id").Positive().Optional().Nillable().Comment("关联交接事项"),
		hcmOptionalText("proof_kind", "交接证明类型", 24), hcmOptionalText("proof_key", "交接证明键", 64),
		field.Int64("reply_to").Positive().Optional().Nillable().Comment("被处置的待核证据"),
	}
}

// Indexes 保留事件版本、交接证明、处置结果唯一及全部关联反查。
func (HcmPerEvidence) Indexes() []ent.Index {
	keys := perBookRefs("evidence", "revision_id", "followup_id", "reply_to", "member_id", "binding_id",
		"actor_key", "principal_key", "command_id", "reason_ref", "proof_key")
	return append(keys,
		index.Fields("tenant_id", "book_id", "revision_id", "event_key", "edition").Unique().StorageKey("ux_per_evidence_event"),
		index.Fields("tenant_id", "book_id", "followup_id", "proof_kind", "proof_key").Unique().StorageKey("ux_per_evidence_handoff"),
		hcmUniqueWhere("ux_per_evidence_reply", "reply_to IS NOT NULL", "tenant_id", "book_id", "reply_to"),
	)
}
