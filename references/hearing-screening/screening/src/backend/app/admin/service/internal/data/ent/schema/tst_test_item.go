package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"

	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
)

// TstTestItem 测试条目表(tst_test_items)。
// 测试库原子资产,被组合引用后锚定保护(name/code/data_type/side/unit/entry_mode 不可改)。
type TstTestItem struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (TstTestItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "tst_test_items",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("测试条目表"),
	}
}

// Fields 业务字段(mixin 衍生 id/时间/操作人/租户等不在此声明)。
func (TstTestItem) Fields() []ent.Field {
	return []ent.Field{
		// 所属测试类型ID(弱引用 tst_test_types.id,Service 校验存在且启用)
		field.Uint32("test_type_id").
			Comment("所属测试类型ID(关联tst_test_types.id)"),

		// 条目名称(同类型内唯一)
		field.String("name").
			NotEmpty().
			MaxLen(50).
			Comment("条目名称(同类型内唯一)"),

		// 条目编码(建后不可改,检测结果快照与设备回填的稳定锚点)
		field.String("code").
			NotEmpty().
			Immutable().
			MaxLen(50).
			Comment("条目编码(建后不可改,回填/快照锚点)"),

		// 数据类型(锚点字段,被组合引用后不可改)
		field.Enum("data_type").
			NamedValues("Number", "NUMBER", "Enum", "ENUM", "Text", "TEXT").
			Default("NUMBER").
			Comment("数据类型(锚点字段,被引用后不可改)"),

		// 单位(仅 NUMBER 允许非空;值类型+默认值简化回写,设计决策 D-3)
		field.String("unit").
			Optional().
			Default("").
			MaxLen(20).
			Comment("单位(仅NUMBER,如dB HL/daPa/ml)"),

		// 侧别(锚点字段,被引用后不可改)
		field.Enum("side").
			NamedValues("Left", "LEFT", "Right", "RIGHT", "None", "NONE").
			Default("NONE").
			Comment("侧别(锚点字段,被引用后不可改)"),

		// 取值下限(仅 NUMBER;min<max 由 Service 校验)
		field.Float("value_min").
			Optional().
			Nillable().
			Comment("取值下限(仅NUMBER,录入校验用)"),

		// 取值上限(仅 NUMBER)
		field.Float("value_max").
			Optional().
			Nillable().
			Comment("取值上限(仅NUMBER,录入校验用)"),

		// 小数位数 0~2(仅 NUMBER)
		field.Uint32("decimals").
			Default(0).
			Comment("小数位数0~2(仅NUMBER)"),

		// 文本长度上限 1~2000(仅 TEXT,DAT 录入校验消费)
		field.Uint32("text_max_len").
			Default(200).
			Comment("文本长度上限1~2000(仅TEXT)"),

		// 枚举选项(类型化 JSON,仅 ENUM;value 为锚点被引用后集合不可变)
		field.JSON("enum_options", []*hearingtestV1.TestItemOption{}).
			Optional().
			Comment("枚举选项(仅ENUM,value为锚点)"),

		// 录入方式(锚点字段;COMPUTED 只读由系统计算,如 PTA)
		field.Enum("entry_mode").
			NamedValues("Manual", "MANUAL", "Device", "DEVICE", "Computed", "COMPUTED").
			Default("MANUAL").
			Comment("录入方式(锚点字段;COMPUTED系统计算只读)"),

		// 条目-XML 映射配置(仅 entry_mode=DEVICE;严格 schema 由 Service 校验;恒可改不入快照)。
		// ⚠️ ent 按 XML 首字母缩略词生成 Go 字段 XMLMapping,与 pb 的 XmlMapping 名不匹配,
		// copier 按字段名精确匹配会静默丢字段(RR-MAP-01 同类缺陷)——用 copier tag 显式改名对齐。
		field.String("xml_mapping").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			StructTag(`json:"xml_mapping,omitempty" copier:"XmlMapping"`).
			Comment("条目-XML映射配置(仅DEVICE,恒可改不入快照)"),

		// 是否预置(不可删;身份字段不可改,范围/映射可校准)
		field.Bool("is_preset").
			Default(false).
			Immutable().
			Comment("是否预置(不可删,身份字段不可改)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/启用/排序/备注。
func (TstTestItem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.IsEnabled{},
		mixin.SortOrder{},
		mixin.Remark{},
	}
}

// Edges 无实体关系(弱引用在业务层组装,项目惯例)。
func (TstTestItem) Edges() []ent.Edge {
	return nil
}

// Indexes 租户内编码唯一 + 同类型内名称唯一 + 按类型列表。
func (TstTestItem) Indexes() []ent.Index {
	return []ent.Index{
		// 租户内编码唯一(回填/快照锚点)
		index.Fields("tenant_id", "code").
			Unique().
			StorageKey("uix_tst_test_items_tenant_code"),
		// 同类型内名称唯一
		index.Fields("tenant_id", "test_type_id", "name").
			Unique().
			StorageKey("uix_tst_test_items_type_name"),
		// 租户内按类型列表
		index.Fields("tenant_id", "test_type_id").
			StorageKey("idx_tst_test_items_tenant_type"),
	}
}
