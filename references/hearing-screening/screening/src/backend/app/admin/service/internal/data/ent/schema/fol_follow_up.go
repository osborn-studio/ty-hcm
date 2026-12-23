package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// FolFollowUp 回访留痕表 Schema（FOL 模块，设计 docs/modules/fol-db-and-flow.md §2.2）。
// 每次回访/改期/终止/重新打开动作生成一条记录，承载完整留痕（BR-03）。
// append-only：无逻辑删除（历史留痕不可改，FOL-R02）、无 update 接口；仅随受试记录归档。
// ⚠️ 用显式 operated_by 承载操作人，故不叠加 OperatorID mixin（避免 created_by/updated_by 与回访时间语义混淆）；
// 关系（受试记录/活动）在 service 层组装，不靠 ent edges。
type FolFollowUp struct {
	ent.Schema
}

// Annotations 表注解：业务域前缀 sys_fol_（设计 §1.3）。
func (FolFollowUp) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_fol_follow_ups",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("回访留痕表（append-only）"),
	}
}

// Fields 业务字段。
func (FolFollowUp) Fields() []ent.Field {
	return []ent.Field{
		// 所属受试记录ID（逻辑FK→sys_fol_subject_journeys.id）
		field.Uint32("subject_record_id").
			Comment("所属受试记录ID（逻辑FK→sys_fol_subject_journeys.id）"),

		// 所属活动ID（逻辑FK冗余，按场次统计）
		field.Uint32("activity_id").
			Comment("所属活动ID（逻辑FK冗余，按场次统计）"),

		// 回访动作类型（FOL-R03 累积推演；NamedValues 顺序对齐 proto ResultType 编号，mapper 按编号映射）
		field.Enum("result_type").
			Comment("回访动作类型（WILLING愿意到店+预约/UNWILLING不愿到店/RESCHEDULE改期/TERMINATE终止跟进/REOPEN重新打开）").
			NamedValues(
				"Willing", "WILLING",
				"Unwilling", "UNWILLING",
				"Reschedule", "RESCHEDULE",
				"Terminate", "TERMINATE",
				"Reopen", "REOPEN",
			),

		// 意愿结果（result_type=WILLING/UNWILLING 时必填；复用旅程宿主 WillingToVisit 语义，ent 侧值 WILLING/UNWILLING）
		field.Enum("willing_to_visit").
			Comment("意愿结果（WILLING/UNWILLING 时必填）").
			NamedValues(
				"Willing", "WILLING",
				"Unwilling", "UNWILLING",
			).
			Optional().
			Nillable(),

		// 本次动作预约门店（result_type=WILLING/RESCHEDULE 时填写）
		field.Uint32("appointed_store_id").
			Comment("本次动作预约门店ID").
			Optional().
			Nillable(),

		// 本次动作预约时间
		field.Time("appointment_time").
			Comment("本次动作预约时间").
			Optional().
			Nillable(),

		// 本次动作预约时间段
		field.String("appointment_slot").
			Comment("本次动作预约时间段code").
			MaxLen(20).
			Optional().
			Nillable(),

		// 改期前门店（result_type=RESCHEDULE 留痕）
		field.Uint32("previous_store_id").
			Comment("改期前门店ID（RESCHEDULE留痕）").
			Optional().
			Nillable(),

		// 改期前时间（result_type=RESCHEDULE 留痕）
		field.Time("previous_appointment_time").
			Comment("改期前预约时间（RESCHEDULE留痕）").
			Optional().
			Nillable(),

		// 改期前时间段（result_type=RESCHEDULE 留痕）
		field.String("previous_slot").
			Comment("改期前时间段（RESCHEDULE留痕）").
			MaxLen(20).
			Optional().
			Nillable(),

		// 终止原因（result_type=TERMINATE 时必填，FOL-R14；NamedValues 顺序对齐 proto TerminateReason 编号）
		field.Enum("terminate_reason").
			Comment("终止原因（TERMINATE时必填：NO_SHOW爽约/UNREACHABLE联系不上/GIVE_UP自愿放弃/OTHER其他）").
			NamedValues(
				"NoShow", "NO_SHOW",
				"Unreachable", "UNREACHABLE",
				"GiveUp", "GIVE_UP",
				"Other", "OTHER",
			).
			Optional().
			Nillable(),

		// 重新打开原因（result_type=REOPEN 时必填，≤200）
		field.String("reopen_reason").
			Comment("重新打开原因（REOPEN时必填，≤200）").
			MaxLen(200).
			Optional().
			Nillable(),

		// 重新打开目标状态（result_type=REOPEN，改意愿场景前端带 PENDING_FOLLOWUP，FOL-R15；ent 侧值对齐旅程目标态）
		field.Enum("restore_to").
			Comment("重新打开目标状态（改意愿带PENDING_FOLLOWUP：PENDING_FOLLOWUP恢复待回访/APPOINTED恢复已预约）").
			NamedValues(
				"PendingFollowup", "PENDING_FOLLOWUP",
				"Appointed", "APPOINTED",
			).
			Optional().
			Nillable(),

		// 备注（terminate_reason=OTHER 时必填）
		field.String("remark").
			Comment("备注（terminate_reason=OTHER时必填）").
			MaxLen(200).
			Optional().
			Nillable(),

		// 操作人ID（auth.FromContext 取回访人员ID，对应附录5.7"回访人员ID"）
		field.Uint32("operated_by").
			Comment("操作人ID（回访人员ID）"),

		// 操作时间（对应附录5.7"回访时间"）
		field.Time("operated_at").
			Comment("操作时间（回访时间）"),
	}
}

// Mixin 自增主键 + 时间审计（无 OperatorID——用显式 operated_by 避免歧义；无 TenantID——随宿主；无 deleted_token——append-only）。
func (FolFollowUp) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
	}
}

// Indexes 索引（设计 §2.2）。
func (FolFollowUp) Indexes() []ent.Index {
	return []ent.Index{
		// 按受试记录查回访历史（FOL-02 详情）
		index.Fields("subject_record_id").
			StorageKey("idx_sys_fol_followup_record"),

		// 按场次统计回访
		index.Fields("activity_id", "operated_at").
			StorageKey("idx_sys_fol_followup_activity_time"),
	}
}
