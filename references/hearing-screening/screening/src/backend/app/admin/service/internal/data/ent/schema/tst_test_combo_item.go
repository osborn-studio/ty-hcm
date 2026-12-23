package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// TstTestComboItem 测试组合条目挂载表(tst_test_combo_items)。
// ⚠️ 复用 SortOrder mixin 的 sort_order 列(条目顺序=医生录入顺序),不得再自定义 sort_order 字段;
// 组合↔条目引用挂载,关系在 service 层组装,删除组合时 service 层同事务级联清理(设计决策 D-1)。
type TstTestComboItem struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (TstTestComboItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "tst_test_combo_items",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("测试组合条目挂载表"),
	}
}

// Fields 业务字段(sort_order 由 mixin.SortOrder 提供,不在此声明)。
func (TstTestComboItem) Fields() []ent.Field {
	return []ent.Field{
		// 所属组合ID(弱引用 tst_test_combos.id,删除组合时 service 层级联清理)
		field.Uint32("combo_id").
			Comment("所属组合ID(关联tst_test_combos.id)"),

		// 引用条目ID(弱引用+引用态守卫,不冗余条目内容)
		field.Uint32("test_item_id").
			Comment("引用条目ID(引用态守卫保证不悬空)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/排序(复用 sort_order)。
func (TstTestComboItem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.SortOrder{},
	}
}

// Edges 无实体关系(弱引用在业务层组装,项目惯例)。
func (TstTestComboItem) Edges() []ent.Edge {
	return nil
}

// Indexes 同组合不重复挂载同一条目 + 按组合取有序列表 + 条目引用反查。
func (TstTestComboItem) Indexes() []ent.Index {
	return []ent.Index{
		// 同一组合不重复挂载同一条目
		index.Fields("combo_id", "test_item_id").
			Unique().
			StorageKey("uix_tst_test_combo_items_ci"),
		// 按组合取有序挂载列表
		index.Fields("combo_id", "sort_order").
			StorageKey("idx_tst_test_combo_items_c_sort"),
		// 条目引用守卫反查与被引用数聚合
		index.Fields("test_item_id").
			StorageKey("idx_tst_test_combo_items_item"),
	}
}
