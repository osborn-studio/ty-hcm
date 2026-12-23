package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// TstTestCombo 测试组合表(tst_test_combos),镜像 sys_que_questionnaires 生命周期设计。
// ⚠️ 严禁叠加 SwitchStatus mixin(其 status 列与下述自定义 status 列名冲突);
// description 复用 mixin.Description;条目挂载关系在 service 层组装,不靠 ent edges。
type TstTestCombo struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (TstTestCombo) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "tst_test_combos",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("测试组合表"),
	}
}

// Fields 业务字段(description 由 mixin.Description 提供,不在此声明)。
func (TstTestCombo) Fields() []ent.Field {
	return []ent.Field{
		// 组合名称(租户内模板/非模板命名空间各自唯一)
		field.String("name").
			NotEmpty().
			MaxLen(50).
			Comment("组合名称"),

		// 是否模板(模板恒 DRAFT,永不发布/锁定)
		field.Bool("is_template").
			Default(false).
			Comment("是否模板(模板恒DRAFT)"),

		// 生命周期态(仅 UI 展示,权威性由编辑期 isUsed 兜底)
		field.Enum("status").
			NamedValues("Draft", "DRAFT", "Published", "PUBLISHED", "Locked", "LOCKED").
			Default("DRAFT").
			Comment("生命周期态(仅UI展示)"),

		// 结构版本号(条目构成/顺序变更 +1,ACT 快照锚点)
		field.Uint32("struct_version").
			Default(1).
			Comment("结构版本号(ACT快照锚点)"),

		// 乐观锁版本号(每次 UPDATE 自增,手写 WHERE id AND lock_version)
		field.Uint32("lock_version").
			Default(0).
			Comment("乐观锁版本号(每次UPDATE自增)"),

		// 溯源类型
		field.Enum("source_type").
			NamedValues("New", "NEW", "Template", "TEMPLATE", "Copy", "COPY").
			Default("NEW").
			Comment("溯源类型"),

		// 来源组合/模板ID(NEW 时 NULL,弱引用允许悬空)
		field.Uint32("source_id").
			Optional().
			Nillable().
			Comment("来源组合/模板ID(NEW时为空)"),

		// 发布时间(撤回保留,重发覆盖)
		field.Time("published_at").
			Optional().
			Nillable().
			Comment("发布时间(撤回保留,重发覆盖)"),

		// 发布人
		field.Uint32("published_by").
			Optional().
			Nillable().
			Comment("发布人"),

		// 锁定时间(MarkUsed 写入)
		field.Time("locked_at").
			Optional().
			Nillable().
			Comment("锁定时间(MarkUsed写入)"),

		// 预置模板(不可编辑/删除,可复制)
		field.Bool("is_preset").
			Default(false).
			Immutable().
			Comment("预置模板(不可编辑删除,可复制)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/启用/说明(无 SwitchStatus)。
func (TstTestCombo) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.IsEnabled{},
		mixin.Description{},
	}
}

// Edges 无实体关系(弱引用在业务层组装,项目惯例)。
func (TstTestCombo) Edges() []ent.Edge {
	return nil
}

// Indexes 名称唯一(模板/非模板命名空间) + 状态筛选 + 租户列表。
func (TstTestCombo) Indexes() []ent.Index {
	return []ent.Index{
		// 租户内名称在"模板/非模板"命名空间各自唯一
		index.Fields("tenant_id", "name", "is_template").
			Unique().
			StorageKey("uix_tst_test_combos_tenant_name_template"),
		// 按状态筛选
		index.Fields("status").
			StorageKey("idx_tst_test_combos_status"),
		// 租户列表
		index.Fields("tenant_id").
			StorageKey("idx_tst_test_combos_tenant_id"),
	}
}
