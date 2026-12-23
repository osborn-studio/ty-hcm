package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// TestResult 检测结果表(sys_dat_test_results)。
// 粒度:一受试记录 × 一条目 = 一行(侧别是 TST 条目自身属性,不是本表维度,设计 §2.2 表 2)。
// 双轨值:value_* 为展示值(人工修正恒优先),device_* 为设备侧最新原始值留痕(G-8 幂等键=device_measured_at)。
// 弱引用(subject_id/item_id)在 service 层组装校验,不靠 ent edges(全仓惯例)。
type TestResult struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (TestResult) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_dat_test_results",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("检测结果表"),
	}
}

// Fields 业务字段(mixin 衍生 id/时间/操作人/租户不在此声明)。
func (TestResult) Fields() []ent.Field {
	return []ent.Field{
		// 受试记录(逻辑 FK→sys_dat_subjects.id)
		field.Uint32("subject_id").
			Comment("受试记录ID(逻辑FK→sys_dat_subjects.id)"),

		// 冗余自 subject(换绑守卫 EXISTS + 场次聚合,对齐 answers 表冗余惯例)
		field.String("activity_code").
			NotEmpty().
			MaxLen(50).
			Comment("活动场次编码(冗余,守卫与聚合用)"),

		// 测试条目(逻辑 FK→tst_test_items.id)
		field.Uint32("item_id").
			Comment("测试条目ID(逻辑FK→tst_test_items.id)"),

		// 条目编码冗余锚点(tst_test_items.code 不可变;条目改名/停用后历史仍可读,导出免 JOIN)
		field.String("item_code").
			NotEmpty().
			Immutable().
			MaxLen(50).
			Comment("条目编码(冗余锚点,建后不可改)"),

		// NUMBER/COMPUTED 展示值(听阈 dB HL、PTA 等)
		field.Float("value_num").
			Optional().
			Nillable().
			Comment("数值型展示值(NUMBER/COMPUTED)"),

		// ENUM 选项 value / TEXT 展示值
		field.String("value_str").
			Optional().
			Default("").
			Comment("字符串型展示值(ENUM选项value/TEXT)"),

		// 缺测标记(SM-02;与值互斥,置 true 时 Service 清空 value_*)
		field.Bool("is_missing").
			Default(false).
			Comment("缺测标记(与值互斥)"),

		// 缺测原因(is_missing=true 时必填)
		field.Enum("missing_reason").
			NamedValues(
				"Refused", "REFUSED",
				"DeviceFault", "DEVICE_FAULT",
				"Other", "OTHER",
			).
			Optional().
			Comment("缺测原因(REFUSED/DEVICE_FAULT/OTHER)"),

		// 缺测原因备注(OTHER 时必填,≤200 字)
		field.String("missing_note").
			Optional().
			Default("").
			MaxLen(200).
			Comment("缺测原因备注(OTHER必填)"),

		// 展示值来源(MANUAL 优先级最高:设备回填不覆盖人工值;COMPUTED 仅系统写)
		field.Enum("source").
			NamedValues(
				"Manual", "MANUAL",
				"Device", "DEVICE",
				"Computed", "COMPUTED",
			).
			Default("MANUAL").
			Comment("展示值来源(MANUAL/DEVICE/COMPUTED)"),

		// 设备侧原始数值(人工修正后仍持续更新留痕)
		field.Float("device_value_num").
			Optional().
			Nillable().
			Comment("设备侧原始数值(留痕)"),

		// 设备侧原始字符串值
		field.String("device_value_str").
			Optional().
			Default("").
			Comment("设备侧原始字符串值(留痕)"),

		// 设备测量时间(曲线 TNoahDateTime/Action DateTime)——G-8 幂等比较键,更新才覆盖
		field.Time("device_measured_at").
			Optional().
			Nillable().
			Comment("设备测量时间(G-8幂等比较键)"),

		// 最近一次回填来源文件(留痕/排障,逻辑 FK→dev_device_files.id,0=无)
		field.Uint32("device_file_id").
			Optional().
			Default(0).
			Comment("回填来源文件ID(0=无)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户。
func (TestResult) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Edges 无实体关系(弱引用在业务层组装,项目惯例)。
func (TestResult) Edges() []ent.Edge {
	return nil
}

// Indexes 行粒度唯一 + 换绑守卫/场次聚合 + 租户。
func (TestResult) Indexes() []ent.Index {
	return []ent.Index{
		// 一受试记录一条目仅一行(回填 upsert 依据)
		index.Fields("subject_id", "item_id").
			Unique().
			StorageKey("uix_dat_results_subject_item"),
		// 换绑守卫 EXISTS + 场次批量预载
		index.Fields("tenant_id", "activity_code").
			StorageKey("idx_dat_results_tenant_activity"),
		// 租户维度聚合
		index.Fields("tenant_id").
			StorageKey("idx_dat_results_tenant_id"),
	}
}
