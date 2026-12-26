// 报到事实、查验尝试和处置决定按企业账套保留完整来源。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerArrival 保存实际报到、亲验和后续更正事实。
type HcmPerArrival struct{ ent.Schema }

// Annotations 映射追加式报到事实表。
func (HcmPerArrival) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_arrival", "人事报到事实")
}

// Fields 分开保存实际日、记录时刻和亲验时刻，经办身份沿用原单约定。
func (HcmPerArrival) Fields() []ent.Field {
	cols := append(hcmBookFields(), perCaseActor()...)
	return append(cols,
		field.Int64("case_id").Positive().Comment("来源原单"),
		field.Int64("revision_id").Positive().Comment("来源修订"),
		field.Int64("prior_id").Positive().Optional().Nillable().Comment("本表前条事实"),
		hcmText("episode_key", "同一次报到键", 64), field.Int64("fact_no").Positive().Comment("事实序号"),
		hcmText("kind", "报到事实类别", 24), hcmDate("actual_day", "实际报到日", true),
		field.Time("inspected_at").Optional().Nillable().Comment("亲验时刻"),
		hcmText("proof_ref", "事实出处", 128), hcmRegistrationDigest("basis_digest", "核准依据摘要", false),
		field.Int64("lock_id").Positive().Optional().Nillable().Comment("关联期间锁"),
	)
}

// Indexes 约束来源命令事实类别，并为全部关联列提供企业账套前缀反查。
func (HcmPerArrival) Indexes() []ent.Index {
	keys := perBookRefs("arrival", "case_id", "revision_id", "prior_id", "episode_key", "member_id", "binding_id",
		"actor_key", "principal_key", "command_id", "proof_ref", "lock_id", "reason_ref")
	return append(keys,
		index.Fields("tenant_id", "book_id", "command_id", "kind", "case_id").Unique().StorageKey("ux_per_arrival_command"),
		index.Fields("tenant_id", "book_id", "case_id", "id").StorageKey("ix_per_arrival_case"),
	)
}

// HcmPerArrivalCheck 保存同一查验尝试的逐版结果。
type HcmPerArrivalCheck struct{ ent.Schema }

// Annotations 映射报到查验尝试表。
func (HcmPerArrivalCheck) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_arrival_check", "人事报到查验尝试")
}

// Fields 原执行和改动执行分别关联，受阻项只存受控结构。
func (HcmPerArrivalCheck) Fields() []ent.Field {
	cols := hcmBookFields()
	return append(cols,
		field.Int64("case_id").Positive().Comment("原单"),
		field.Int64("revision_id").Positive().Comment("原批准修订"),
		field.Int64("arrival_id").Positive().Comment("报到事实"),
		field.Int64("inspection_id").Positive().Optional().Nillable().Comment("亲验记录"),
		// 原执行与改期执行独立追溯。
		hcmText("try_key", "查验尝试键", 64),
		field.Int64("change_revision_id").Positive().Optional().Nillable().Comment("改期修订"),
		field.Int64("entry_exec_id").Positive().Comment("原入职执行"),
		field.Int64("change_exec_id").Positive().Optional().Nillable().Comment("改动执行"),
		field.Int64("edition").Positive().Comment("查验版本"), hcmText("state", "查验状态", 24),
		hcmJSON("blocks", "受控受阻事项"), field.Int64("command_id").Positive().Comment("来源命令"),
	)
}

// Indexes 同一尝试按版本追加，同版重复由唯一键拒绝。
func (HcmPerArrivalCheck) Indexes() []ent.Index {
	keys := perBookRefs("arrival_check", "case_id", "revision_id", "arrival_id", "inspection_id", "try_key",
		"change_revision_id", "entry_exec_id", "change_exec_id", "command_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "try_key", "edition").Unique().StorageKey("ux_per_arrival_check_try"),
		index.Fields("tenant_id", "book_id", "case_id", "arrival_id", "id").StorageKey("ix_per_arrival_check_case"),
	)
}

// HcmPerDecision 保存取消、终止、替代核实和恢复处置。
type HcmPerDecision struct{ ent.Schema }

// Annotations 映射人事处置决定表。
func (HcmPerDecision) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_decision", "人事处置决定")
}

// Fields 记录执行版本、经办人与独立复核人，状态由写入方显式提供。
func (HcmPerDecision) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols, perCaseActor()...)
	cols = append(cols, perReviewChecker()...)
	cols = append(cols, perDecisionColumns()...)
	return append(cols, field.Time("decided_at").Optional().Nillable().Comment("决定时刻"))
}

// perDecisionColumns 处置依据与执行代次分列，未发生事项保持空值。
func perDecisionColumns() []ent.Field {
	return []ent.Field{
		field.Int64("revision_id").Positive().Comment("处置修订"),
		field.Int64("execution_id").Positive().Optional().Nillable().Comment("关联执行"),
		hcmText("kind", "处置类别", 24),
		field.Int64("execution_version").Positive().Optional().Nillable().Comment("执行版本"),
		field.Int64("instruction_generation").Positive().Optional().Nillable().Comment("指令代次"),
		field.Int64("block_id").Positive().Optional().Nillable().Comment("受阻证据"),
		hcmRegistrationDigest("basis_digest", "处置依据摘要", false), hcmText("state", "处置状态", 24),
		hcmOptionalText("evidence_ref", "处置证据引用", 128),
	}
}

// Indexes 同修订同类等待事项唯一，已完成和失效前件继续保留。
func (HcmPerDecision) Indexes() []ent.Index {
	keys := perBookRefs("decision", "revision_id", "execution_id", "block_id", "member_id", "binding_id",
		"actor_key", "principal_key", "command_id", "reason_ref", "check_member_id", "check_binding_id",
		"check_actor_key", "check_principal_key", "check_command_id", "evidence_ref")
	return append(keys,
		hcmUniqueWhere("ux_per_decision_wait", "state = 'WAITING'", "tenant_id", "book_id", "revision_id", "kind"),
		index.Fields("tenant_id", "book_id", "command_id", "revision_id", "kind").Unique().StorageKey("ux_per_decision_command"),
		index.Fields("tenant_id", "book_id", "execution_id", "execution_version", "kind").StorageKey("ix_per_decision_execution"),
	)
}
