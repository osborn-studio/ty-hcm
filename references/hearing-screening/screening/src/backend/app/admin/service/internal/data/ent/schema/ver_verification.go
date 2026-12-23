package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// VerVerification 核销留痕表 Schema（VER 域，append-only，设计 ver-db-and-flow.md §2.1）。
// 每次核销/强制核销一条记录，承载完整留痕（BR-03）。append-only：无 update/delete 接口、无 deleted_token。
// 不用 SwitchStatus（force_verify 为 bool，无业务枚举）；不声明 ent edges（关系 service 层组装）。
type VerVerification struct {
	ent.Schema
}

// Annotations 表注解：VER 域 sys_ver_ 前缀（对齐 sys_fol_*/sys_act_* 同族）
func (VerVerification) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_ver_verifications",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("核销留痕表（append-only，每次核销/强制核销一条）"),
	}
}

// Fields 字段定义（审计通用字段由 Mixin 提供：id/created_at/updated_at/created_by/updated_by/tenant_id/remark）
func (VerVerification) Fields() []ent.Field {
	return []ent.Field{
		// 所属受试记录（逻辑 FK→sys_fol_subject_journeys）
		field.Uint32("subject_record_id").
			Comment("所属受试记录ID（逻辑FK→sys_fol_subject_journeys）"),

		// 所属活动（冗余，从 journey 读，便于按场次/门店统计）
		field.Uint32("activity_id").
			Comment("所属活动ID（冗余，从journey读，按场次/门店统计）"),

		// 核销码快照（8 位纯数字，留痕审计追溯）
		field.String("verify_code").
			Comment("核销码快照（8位纯数字，留痕审计追溯）").
			MaxLen(8).
			NotEmpty(),

		// 预约门店（核销时固化快照）
		field.Uint32("appointed_store_id").
			Comment("预约门店ID（核销时固化快照，历史追溯）"),

		// 实际核销门店（正常核销=预约门店；强制核销≠预约门店）
		field.Uint32("actual_verify_store_id").
			Comment("实际核销门店ID（正常=预约门店；强制核销≠预约门店，VER-R09/R24）"),

		// 是否强制核销（跑错店场景）
		field.Bool("force_verify").
			Comment("是否强制核销（跑错店场景，仅主办方）").
			Default(false),

		// 核销操作人（对应附录 5.7"核销店员 ID"）
		field.Uint32("operated_by").
			Comment("核销操作人ID（核销店员ID，对应附录5.7核销店员ID）"),

		// 核销时间（服务端取北京时间 BR-07）
		field.Time("operated_at").
			Comment("核销时间（服务端取北京时间，对应附录5.7核销时间）"),
	}
}

// Mixin 通用字段组合：自增主键/时间/租户/备注。
// 无 OperatorID（用显式 operated_by 避免 created_by 歧义，同 FOL follow_ups 范式）；
// 无 deleted_token（append-only，核销动作不可撤销 VER-R32）。
func (VerVerification) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.TenantID[uint32]{},
		mixin.Remark{},
	}
}

// Indexes 索引定义（幂等不靠本表唯一索引——BR-05 由 FOL MarkVerified 条件更新 affected=0 保证）
func (VerVerification) Indexes() []ent.Index {
	return []ent.Index{
		// 按受试记录查核销历史（VER-R30 记录列表）
		index.Fields("subject_record_id").
			StorageKey("idx_sys_ver_verify_record"),

		// HOM 核验数量按租户/场次/门店聚合 + 按核销门店过滤（PRD §7.2 提供 HOM）
		index.Fields("tenant_id", "activity_id", "actual_verify_store_id").
			StorageKey("idx_sys_ver_verify_tenant_activity_store"),

		// 按场次统计核销（漏斗）
		index.Fields("activity_id", "operated_at").
			StorageKey("idx_sys_ver_verify_activity_time"),

		// 按核销店员查询
		index.Fields("operated_by").
			StorageKey("idx_sys_ver_verify_operated_by"),
	}
}
