package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// FolCouponIssue 优惠券发放记录表 Schema（FOL 模块 M2，设计 docs/modules/fol-db-and-flow.md §2.3）。
// 承载券发放记录，驱动每人每券限一张（联合唯一）与发放上限统计（CountIssuedByCouponIds 按租户聚合）。
// append-only：无逻辑删除（券配置删除不回收已发放，FOL-R43/ACT-R54）；仅 status+used_at 经使用登记条件更新（FOL-R42）。
// 关系（受试记录/活动/券配置）在 service 层组装，不靠 ent edges。
type FolCouponIssue struct {
	ent.Schema
}

// Annotations 表注解：业务域前缀 sys_fol_（设计 §1.3）。
func (FolCouponIssue) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_fol_coupon_issues",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("优惠券发放记录表（append-only，M2）"),
	}
}

// Fields 业务字段（设计 §2.3）。
func (FolCouponIssue) Fields() []ent.Field {
	return []ent.Field{
		// 领取人（逻辑FK→sys_fol_subject_journeys.id）
		field.Uint32("subject_record_id").
			Comment("领取人受试记录ID（逻辑FK→sys_fol_subject_journeys.id）"),

		// 所属活动ID（冗余，按场次统计）
		field.Uint32("activity_id").
			Comment("所属活动ID（冗余，按场次统计）"),

		// 券配置ID（逻辑FK→sys_act_coupons.id）
		field.Uint32("coupon_id").
			Comment("券配置ID（逻辑FK→sys_act_coupons.id）"),

		// 券名快照（发放时固化，避免配置改名影响展示，≤30）
		field.String("coupon_name").
			Comment("券名快照（发放时固化，≤30）").
			MaxLen(30).
			NotEmpty(),

		// 面额/权益说明快照（发放时固化，≤100）
		field.String("benefit_desc").
			Comment("面额/权益说明快照（发放时固化，≤100）").
			MaxLen(100).
			NotEmpty(),

		// 有效期起（=发放时间）
		field.Time("valid_from").
			Comment("有效期起（=发放时间）"),

		// 有效期止（发放时固化计算，FOL-R44：FIXED_DATE=配置valid_until；RELATIVE_DAYS=发放日+valid_days）
		field.Time("valid_until").
			Comment("有效期止（发放时固化计算，FOL-R44）"),

		// 券状态（FOL-R42 状态机：ISSUED→USED/EXPIRED；NamedValues 顺序对齐 proto CouponIssueStatus 编号，mapper 按编号映射）
		field.Enum("status").
			Comment("券状态（ISSUED已发放/USED已登记使用/EXPIRED已过期）").
			NamedValues(
				"Issued", "ISSUED",
				"Used", "USED",
				"Expired", "EXPIRED",
			).
			Default("ISSUED"),

		// 登记使用时间（VER-03 调本模块接口写入，FOL-R42）
		field.Time("used_at").
			Comment("登记使用时间（VER-03写入）").
			Optional().
			Nillable(),

		// 券核销码（8位纯数字[0-9]{8}，发券时生成；CV-R01；Postgres NULL distinct 允许多条 verify_code IS NULL 的记录共存，券表内唯一不跨表，类型标签 JSON 隔离两流）
		field.String("verify_code").
			Comment("券核销码8位纯数字（发券时生成，Postgres多NULL唯一不冲突）").
			MaxLen(8).
			Optional().
			Nillable(),

		// 券核销码二维码成品图 OSS 地址（Asynq 异步生成回写，内容={"t":"VC","code":...}，CV-R12）
		field.String("verify_qr_image_url").
			Comment("券核销码二维码成品图OSS地址（异步生成回写）").
			MaxLen(500).
			Optional().
			Nillable(),

		// 发放操作人ID（auth.FromContext 取主办人ID）
		field.Uint32("issued_by").
			Comment("发放操作人ID"),

		// 发放时间
		field.Time("issued_at").
			Comment("发放时间"),
	}
}

// Mixin 自增主键 + 时间审计 + 操作人 + 租户（含 TenantID 支撑聚合统计，设计 §2.3；无 deleted_token——append-only）。
func (FolCouponIssue) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Indexes 索引（设计 §2.3）。
func (FolCouponIssue) Indexes() []ent.Index {
	return []ent.Index{
		// 每人每券限一张（FOL-R39，联合唯一兜底重复发放）
		index.Fields("subject_record_id", "coupon_id").
			Unique().
			StorageKey("uix_sys_fol_coupon_record_coupon"),

		// CountIssuedByCouponIds 按租户+券批量聚合（FOL-R40，避免 JOIN 禁循环查库）
		index.Fields("tenant_id", "coupon_id").
			StorageKey("idx_sys_fol_coupon_tenant_coupon"),

		// 按场次+状态统计发放
		index.Fields("activity_id", "status").
			StorageKey("idx_sys_fol_coupon_activity_status"),

		// verify_code 券表内唯一（CV-R01，发券时生成）；Postgres NULL distinct 特性允许 verify_code IS NULL 的记录共存，无需部分索引
		index.Fields("verify_code").
			Unique().
			StorageKey("uix_sys_fol_coupon_verifycode"),
	}
}
