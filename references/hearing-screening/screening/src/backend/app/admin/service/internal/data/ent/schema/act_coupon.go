package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ActCoupon 活动优惠券配置表 Schema（ACT 模块 M2，设计 §2.5）。
// 1:N 关联活动；券名同活动内唯一（ACT-R51）；逻辑删除（随活动删除级联）。
type ActCoupon struct {
	ent.Schema
}

func (ActCoupon) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_act_coupons",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("活动优惠券配置表"),
	}
}

func (ActCoupon) Fields() []ent.Field {
	return []ent.Field{
		// 所属活动 ID（逻辑 FK->sys_act_activities）
		field.Uint32("activity_id").
			Comment("所属活动ID（逻辑FK->sys_act_activities）"),

		// 券名，1～30 字符，同活动内唯一（ACT-R51）
		field.String("name").
			Comment("券名，1～30字符，同活动内唯一").
			MaxLen(30).
			NotEmpty(),

		// 面额/权益说明，1～100 字符
		field.String("benefit_desc").
			Comment("面额/权益说明，1～100字符").
			MaxLen(100).
			NotEmpty(),

		// 有效期类型（自定义枚举，禁用 SwitchStatus）
		field.Enum("validity_type").
			Comment("有效期类型：FIXED_DATE=固定截止日期 / RELATIVE_DAYS=领取后N天").
			NamedValues(
				"FixedDate", "FIXED_DATE",
				"RelativeDays", "RELATIVE_DAYS",
			).
			Default("FIXED_DATE"),

		// 固定截止日期（FIXED_DATE 时必填，≥今天）
		field.Time("valid_until").
			Comment("固定截止日期（FIXED_DATE 时必填，≥今天）").
			Optional().
			Nillable(),

		// 领取后 N 天（RELATIVE_DAYS 时 ∈[1,365]）
		field.Uint32("valid_days").
			Comment("领取后N天（RELATIVE_DAYS 时 ∈[1,365]）").
			Optional().
			Nillable(),

		// 发放上限，≥1；0=无上限（不限总量）
		field.Uint32("issue_limit").
			Comment("发放上限，≥1；0=无上限").
			Default(1),

		// 乐观锁版本号
		field.Uint32("version").
			Comment("乐观锁版本号，编辑每次+1").
			Default(1),

		// 逻辑删除哨兵
		field.Uint64("deleted_token").
			Comment("逻辑删除哨兵：存活=0，删除时写行ID").
			Default(0),
	}
}

// Mixin 自增主键 + 时间审计 + 操作人 + 租户（无 SwitchStatus）
func (ActCoupon) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

func (ActCoupon) Indexes() []ent.Index {
	return []ent.Index{
		// 券名同活动内唯一（存活；删除后可复用）
		index.Fields("activity_id", "name", "deleted_token").
			Unique().
			StorageKey("uix_sys_act_coupon_activity_name_del"),
		// 按活动列券
		index.Fields("activity_id").
			StorageKey("idx_sys_act_coupon_activity"),
	}
}
