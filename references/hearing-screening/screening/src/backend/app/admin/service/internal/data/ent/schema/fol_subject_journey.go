package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// FolSubjectJourney 受试记录旅程状态宿主表 Schema（FOL 模块，设计 docs/modules/fol-db-and-flow.md §2.1）。
// 承载完整 10 态旅程状态（前 7 态由上游写入、FOL 直接驱动后 3 态）、回访意愿、预约信息、核销码、乐观锁。
// 1:1 关联签到表 sys_dat_subjects（签到时由 EnsureSubjectRecordCreated 同步创建，subject_id 唯一索引强制）。
// ⚠️ 严禁叠加 SwitchStatus mixin（其 status 列与 journey_status 枚举列名冲突，同 ACT/QUE/TST 范式）；
// 关系（受试者/活动/门店）在 service 层组装，不靠 ent edges。
type FolSubjectJourney struct {
	ent.Schema
}

// Annotations 表注解：业务域前缀 sys_fol_（设计 §1.3）。
func (FolSubjectJourney) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_fol_subject_journeys",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("受试记录旅程状态宿主表"),
	}
}

// Fields 业务字段（审计/租户/备注通用字段由 Mixin 提供）。
func (FolSubjectJourney) Fields() []ent.Field {
	return []ent.Field{
		// 受试者签到记录ID（逻辑FK→sys_dat_subjects.id，1:1；JOIN 取 subject_no/wechat_user_id，再经 wechat_user_id→sys_users.mobile 取手机号，设计 §7.2）
		field.Uint32("subject_id").
			Comment("受试者签到记录ID（逻辑FK→sys_dat_subjects.id，1:1）"),

		// 所属活动ID（逻辑FK→sys_act_activities.id，冗余便于按场次查询免去JOIN）
		field.Uint32("activity_id").
			Comment("所属活动ID（逻辑FK→sys_act_activities.id，冗余）"),

		// 旅程状态（自定义枚举，10态，禁用 SwitchStatus mixin；NamedValues 顺序对齐 proto JourneyStatus 编号，mapper 按编号映射）
		field.Enum("journey_status").
			Comment("旅程状态（10态：REGISTERED已登记/QUESTIONNAIRE_FILLED已填问卷/TESTING检测中/TEST_COMPLETED检测完成/REPORT_GENERATED报告已生成/PENDING_FOLLOWUP待回访/APPOINTED已预约/VERIFIED已核销/PURCHASED已购机/ENDED已结束）").
			NamedValues(
				"Registered", "REGISTERED",
				"QuestionnaireFilled", "QUESTIONNAIRE_FILLED",
				"Testing", "TESTING",
				"TestCompleted", "TEST_COMPLETED",
				"ReportGenerated", "REPORT_GENERATED",
				"PendingFollowup", "PENDING_FOLLOWUP",
				"Appointed", "APPOINTED",
				"Verified", "VERIFIED",
				"Purchased", "PURCHASED",
				"Ended", "ENDED",
			).
			Default("REGISTERED"),

		// 结束原因（journey_status=ENDED 时必填；reopen 仅受理 REJECT_VISIT/TERMINATED，FOL-R15）
		field.Enum("end_reason").
			Comment("结束原因（ENDED时必填：REJECT_VISIT不愿到店/TERMINATED终止跟进/HEALTHY健康/NOT_ACCEPT_FOLLOWUP不接受回访/AUTO_ENDED自动结束/NO_PURCHASE超期未购机）").
			NamedValues(
				"RejectVisit", "REJECT_VISIT",
				"Terminated", "TERMINATED",
				"Healthy", "HEALTHY",
				"NotAcceptFollowup", "NOT_ACCEPT_FOLLOWUP",
				"AutoEnded", "AUTO_ENDED",
				"NoPurchase", "NO_PURCHASE",
			).
			Optional().
			Nillable(),

		// 是否愿意到店（FOL-03 回访意愿，每次回访刷新冗余；ent 侧值 WILLING/UNWILLING，对齐 proto WillingToVisit 编号 0/1）
		field.Enum("willing_to_visit").
			Comment("是否愿意到店（回访后冗余：WILLING愿意/UNWILLING不愿意）").
			NamedValues(
				"Willing", "WILLING",
				"Unwilling", "UNWILLING",
			).
			Optional().
			Nillable(),

		// 预约门店（FOL-04，意愿=愿意时必填，逻辑FK→sto_stores）
		field.Uint32("appointed_store_id").
			Comment("预约门店ID（逻辑FK→sto_stores，意愿=愿意时必填）").
			Optional().
			Nillable(),

		// 预约到店时间（FOL-05，预约日00:00:00或精确点，≥当前口径）
		field.Time("appointment_time").
			Comment("预约到店时间（预约日00:00:00或精确点，≥当前口径）").
			Optional().
			Nillable(),

		// 预约时间段 code（FOL-R34，MORNING/AFTERNOON/EVENING，与 appointment_time 同级条件必填）
		field.String("appointment_slot").
			Comment("预约时间段code（MORNING/AFTERNOON/EVENING）").
			MaxLen(20).
			Optional().
			Nillable(),

		// 到店时间（用户扫门店码后写入，GetMyVerifyCode 前置条件；APPOINTED 态下可写入）
		field.Time("arrived_at").
			Comment("到店时间（用户扫门店码写入，核销码展示前置条件）").
			Optional().
			Nillable(),

		// 到店门店ID（实际扫的门店，可能与预约门店不同）
		field.Uint32("arrived_store_id").
			Comment("到店门店ID（实际扫的门店，可能与预约门店不同）").
			Optional().
			Nillable(),

		// 核销码（8位纯数字[0-9]{8}，预约后生成；Postgres NULL distinct 允许多条未预约记录共存，BR-04/FOL-R07）
		field.String("verify_code").
			Comment("核销码8位纯数字（预约后生成，Postgres多NULL唯一不冲突）").
			MaxLen(8).
			Optional().
			Nillable(),

		// 核销码状态（4态，列表/详情不含 verify_code 明文，仅此状态字段；ent 侧值 NONE/ACTIVE/INACTIVE/VERIFIED，对齐 proto VerifyCodeStatus 编号 0/1/2/3）
		field.Enum("verify_code_status").
			Comment("核销码状态（NONE未预约/ACTIVE有效/INACTIVE失效/VERIFIED已核销）").
			NamedValues(
				"None", "NONE",
				"Active", "ACTIVE",
				"Inactive", "INACTIVE",
				"Verified", "VERIFIED",
			).
			Default("NONE"),

		// 核销码二维码成品图 OSS 地址（异步生成回写，FOL-R06）
		field.String("verify_qr_image_url").
			Comment("核销码二维码成品图OSS地址（异步生成回写）").
			MaxLen(500).
			Optional().
			Nillable(),

		// 最近回访时间（FOL-R02 同步刷新，名单排序）
		field.Time("last_followup_at").
			Comment("最近回访时间（名单排序）").
			Optional().
			Nillable(),

		// 最近回访结果（FOL-R03 口径，跳过 TERMINATE/REOPEN；ent 侧值 WILLING/UNWILLING/RESCHEDULE，对齐 proto LastFollowupResult 编号 0/1/2）
		field.Enum("last_followup_result").
			Comment("最近回访结果（WILLING愿意/UNWILLING不愿/RESCHEDULE改期）").
			NamedValues(
				"Willing", "WILLING",
				"Unwilling", "UNWILLING",
				"Reschedule", "RESCHEDULE",
			).
			Optional().
			Nillable(),

		// 进入待回访时间（SM-09 分流写入，名单排序/过滤）
		field.Time("enter_pending_followup_at").
			Comment("进入待回访时间（SM-09写入，名单排序/过滤）").
			Optional().
			Nillable(),

		// 乐观锁版本号（状态条件更新 WHERE id AND journey_status AND version 每次+1，BR-06）
		field.Uint32("version").
			Comment("乐观锁版本号（状态条件更新每次+1）").
			Default(1),

		// 逻辑删除哨兵：存活=0，删除时写行ID（DD-03）
		field.Uint64("deleted_token").
			Comment("逻辑删除哨兵：存活=0，删除时写行ID").
			Default(0),
	}
}

// Mixin 通用字段组合（无 SwitchStatus——journey_status 为业务自定义枚举）。
func (FolSubjectJourney) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.Remark{},
	}
}

// Indexes 索引（设计 §2.1）。
func (FolSubjectJourney) Indexes() []ent.Index {
	return []ent.Index{
		// subject_id 唯一：1:1 关联签到记录（每受试者每活动一条旅程记录）
		index.Fields("subject_id").
			Unique().
			StorageKey("uix_sys_fol_journey_subject"),

		// verify_code 全局唯一（BR-04）；Postgres NULL distinct 特性允许多条未预约记录（verify_code IS NULL）共存，无需部分索引
		index.Fields("verify_code").
			Unique().
			StorageKey("uix_sys_fol_journey_verifycode"),

		// FOL-01 待回访名单查询（WHERE journey_status='PENDING_FOLLOWUP'）
		index.Fields("activity_id", "journey_status").
			StorageKey("idx_sys_fol_journey_activity_status"),

		// 名单按最近回访时间排序
		index.Fields("activity_id", "last_followup_at").
			StorageKey("idx_sys_fol_journey_activity_followup"),

		// 名单按进入待回访时间排序/过滤
		index.Fields("activity_id", "enter_pending_followup_at").
			StorageKey("idx_sys_fol_journey_activity_enter"),

		// VER-01 待核销名单收敛查询（WHERE journey_status='APPOINTED'，按预约门店）
		index.Fields("activity_id", "appointed_store_id", "journey_status").
			StorageKey("idx_sys_fol_journey_verify_store"),

		// 到店门店+状态查询（核销名单 + 到店统计）
		index.Fields("arrived_store_id", "journey_status").
			StorageKey("idx_sys_fol_journey_arrived_store"),
	}
}
