package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// TstTestType 测试类型表(tst_test_types)。
// 测试库顶层分类(纯音测听/言语/OAE+阻抗/耳科检查),被条目引用后不可删除;
// 预置类型(is_preset)不可删除且 name/code 不可改。
type TstTestType struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (TstTestType) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "tst_test_types",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("测试类型表"),
	}
}

// Fields 业务字段(mixin 衍生 id/时间/操作人/租户等不在此声明)。
func (TstTestType) Fields() []ent.Field {
	return []ent.Field{
		// 类型名称(租户内唯一)
		field.String("name").
			NotEmpty().
			MaxLen(50).
			Comment("类型名称(租户内唯一)"),

		// 类型编码(建后不可改,预置/条目/回填的稳定锚点)
		field.String("code").
			NotEmpty().
			Immutable().
			MaxLen(50).
			Comment("类型编码(建后不可改,稳定锚点)"),

		// 是否预置(预置不可删,name/code 不可改)
		field.Bool("is_preset").
			Default(false).
			Immutable().
			Comment("是否预置(预置不可删,name/code不可改)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/启用/排序/说明。
func (TstTestType) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.IsEnabled{},
		mixin.SortOrder{},
		mixin.Description{},
	}
}

// Edges 无实体关系(弱引用在业务层组装,项目惯例)。
func (TstTestType) Edges() []ent.Edge {
	return nil
}

// Indexes 租户内 code/name 唯一 + 租户列表。
func (TstTestType) Indexes() []ent.Index {
	return []ent.Index{
		// 租户内编码唯一
		index.Fields("tenant_id", "code").
			Unique().
			StorageKey("uix_tst_test_types_tenant_code"),
		// 租户内名称唯一
		index.Fields("tenant_id", "name").
			Unique().
			StorageKey("uix_tst_test_types_tenant_name"),
		// 租户列表
		index.Fields("tenant_id").
			StorageKey("idx_tst_test_types_tenant_id"),
	}
}
