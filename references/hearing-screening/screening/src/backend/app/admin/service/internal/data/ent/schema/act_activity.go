package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ActActivity 活动主表 Schema（ACT 模块，设计依据 docs/modules/act-db-and-flow.md §2.1）
// ⚠️ 严禁叠加 SwitchStatus mixin（其 status 列与下述自定义 status 枚举列名冲突，同 QUE/TST 范式）；
// 关系（协办门店/快照/优惠券）在 service 层组装，不靠 ent edges。
type ActActivity struct {
	ent.Schema
}

// Annotations 表注解：业务域前缀 sys_act_（设计 §1.3）
func (ActActivity) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_act_activities",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("听筛活动主表"),
	}
}

// Fields 业务字段（审计/租户/备注通用字段由 Mixin 提供）
func (ActActivity) Fields() []ent.Field {
	return []ent.Field{
		// 活动编码，^ACT-[0-9]{8}-[0-9]{2,3}$，服务端 Redis 取号生成（ACT-R24/§6.1）
		field.String("code").
			Comment("活动编码 ^ACT-[0-9]{8}-[0-9]{2,3}$，服务端生成，创建后不可变").
			MaxLen(20).
			Optional().
			Nillable(),

		// 活动名称，1～50 字符（ACT-R22）
		field.String("name").
			Comment("活动名称，1～50字符").
			MaxLen(50).
			NotEmpty().
			Optional().
			Nillable(),

		// 场次开始/结束日期（北京时间，日期语义，边界见 ACT-R03）
		field.Time("start_date").
			Comment("场次开始日期（北京时间，日期语义，边界 startDate 00:00:00）").
			Optional().
			Nillable(),
		field.Time("end_date").
			Comment("场次结束日期（≥start_date，边界 endDate 次日 00:00:00）").
			Optional().
			Nillable(),

		// 活动状态（自定义枚举，禁用 SwitchStatus mixin）
		field.Enum("status").
			Comment("活动状态：DRAFT=草稿 / PUBLISHED=已发布 / IN_PROGRESS=进行中 / ENDED=已结束 / CLOSED=已关闭（默认草稿）").
			NamedValues(
				"Draft", "DRAFT",
				"Published", "PUBLISHED",
				"InProgress", "IN_PROGRESS",
				"Ended", "ENDED",
				"Closed", "CLOSED",
			).
			Default("DRAFT"),

		// 地点信息（ACT-R24a）
		field.String("place_name").
			Comment("地点名称，1～50字符").
			MaxLen(50).
			Optional().
			Nillable(),
		field.String("province").
			Comment("省（行政区划名称，1～32字符）").
			MaxLen(32).
			Optional().
			Nillable(),
		field.String("city").
			Comment("市（行政区划名称）").
			MaxLen(32).
			Optional().
			Nillable(),
		field.String("district").
			Comment("区/县（行政区划名称）").
			MaxLen(32).
			Optional().
			Nillable(),
		field.String("address").
			Comment("详细地址，1～200字符").
			MaxLen(200).
			Optional().
			Nillable(),

		// 经纬度，定点数防精度漂移（同 STO-R26）
		field.Float("longitude").
			Comment("经度，[-180,180]，6位小数").
			SchemaType(map[string]string{
				dialect.MySQL:    "decimal(10,6)",
				dialect.Postgres: "numeric(10,6)",
			}).
			Optional().
			Nillable(),
		field.Float("latitude").
			Comment("纬度，[-90,90]，6位小数").
			SchemaType(map[string]string{
				dialect.MySQL:    "decimal(10,6)",
				dialect.Postgres: "numeric(10,6)",
			}).
			Optional().
			Nillable(),

		// 归属社区字典 code（ACT-R24b）
		field.String("community_code").
			Comment("归属社区字典 code ^[A-Za-z0-9_]{1,32}$").
			MaxLen(32).
			Optional().
			Nillable(),

		// 关联问卷/测试组合（逻辑 FK，发布前可换，发布后不可换）
		field.Uint32("questionnaire_id").
			Comment("关联问卷ID（逻辑FK→sys_que_questionnaires，草稿可空）").
			Optional().
			Nillable(),
		field.Uint32("test_combo_id").
			Comment("关联测试组合ID（逻辑FK→tst_test_combos，草稿可空）").
			Optional().
			Nillable(),

		// 活动二维码字段（验证码明文仅经 GetQrCode 返回，权限隔离；设计 §2.1）
		field.String("qr_verify_code").
			Comment("活动二维码当前验证码，8位[0-9a-z]，发布后生成（Q-A7 口径②下为空）").
			MaxLen(8).
			Optional().
			Nillable(),
		field.String("qr_image_url").
			Comment("二维码成品图MinIO地址（承载 activityCode，ACT-R14）").
			MaxLen(500).
			Optional().
			Nillable(),
		field.Time("qr_refreshed_at").
			Comment("验证码最近刷新时间（首次=发布时间）").
			Optional().
			Nillable(),
		field.Uint32("qr_refreshed_by").
			Comment("验证码最近刷新操作人用户ID").
			Optional().
			Nillable(),

		// 发布/关闭留痕
		field.Time("published_at").
			Comment("发布时间").
			Optional().
			Nillable(),
		field.Uint32("published_by").
			Comment("发布操作人用户ID").
			Optional().
			Nillable(),
		field.Time("closed_at").
			Comment("关闭时间").
			Optional().
			Nillable(),
		field.Uint32("closed_by").
			Comment("关闭操作人用户ID").
			Optional().
			Nillable(),

		// 乐观锁版本号（手写 WHERE id AND version，BR-06）
		field.Uint32("version").
			Comment("乐观锁版本号，业务编辑/状态变更每次+1").
			Default(1),

		// 逻辑删除哨兵：存活=0，删除时写行ID（DD-03）
		field.Uint64("deleted_token").
			Comment("逻辑删除哨兵：存活=0，删除时写行ID；配合唯一索引实现条件唯一").
			Default(0),
	}
}

// Mixin 通用字段组合（无 SwitchStatus——status 为业务自定义枚举）
func (ActActivity) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.Remark{},
	}
}

// Indexes 索引（设计 §2.1）
func (ActActivity) Indexes() []ent.Index {
	return []ent.Index{
		// code 存活唯一：存活记录 deleted_token=0 同 code 冲突；已删 token=行ID 互不冲突 → code 可复用
		index.Fields("tenant_id", "code", "deleted_token").
			Unique().
			StorageKey("uix_sys_act_tenant_code_del"),

		// 定时任务扫描"进行中→已结束"+ 列表按状态过滤（ACT-R03）
		index.Fields("status", "end_date").
			StorageKey("idx_sys_act_status_enddate"),

		// 定时任务"已发布→进行中"+ DAT 六个月过滤
		index.Fields("start_date").
			StorageKey("idx_sys_act_startdate"),

		// 租户内列表
		index.Fields("tenant_id", "status").
			StorageKey("idx_sys_act_tenant_status"),

		// 反查引用（QUE/TST 删除边界校验）
		index.Fields("questionnaire_id").
			StorageKey("idx_sys_act_questionnaire"),
		index.Fields("test_combo_id").
			StorageKey("idx_sys_act_test_combo"),
	}
}
