package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ActActivityStore 协办门店关联表 Schema（ACT 模块，设计 §2.2）。
// append-only：无逻辑删除（移除被业务禁止，ACT-R30 仅草稿可移除走物理删除）；租户随活动（不冗余 TenantID）。
type ActActivityStore struct {
	ent.Schema
}

func (ActActivityStore) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_act_activity_stores",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("活动协办门店关联表"),
	}
}

func (ActActivityStore) Fields() []ent.Field {
	return []ent.Field{
		// 活动 ID（逻辑 FK→sys_act_activities）
		field.Uint32("activity_id").
			Comment("活动ID（逻辑FK→sys_act_activities）"),

		// 门店 ID（逻辑 FK→sto_stores，启用状态）
		field.Uint32("store_id").
			Comment("门店ID（逻辑FK→sto_stores，启用状态）"),

		// 添加操作人（审计，ACT-R28）
		field.Uint32("added_by").
			Comment("添加操作人用户ID").
			Optional().
			Nillable(),

		// 添加时间
		field.Time("added_at").
			Comment("添加时间").
			Optional().
			Nillable(),
	}
}

// Mixin 自增主键 + 时间审计 + 操作人（无 TenantID——租户随活动；无 Remark）
func (ActActivityStore) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
	}
}

func (ActActivityStore) Indexes() []ent.Index {
	return []ent.Index{
		// (activity_id, store_id) 联合唯一：防重复添加（ACT-R28 批量新增去重）
		index.Fields("activity_id", "store_id").
			Unique().
			StorageKey("uix_sys_act_store_activity_store"),
		// 反查门店被哪些活动引用（STO 删除校验 + 数据可见范围）
		index.Fields("store_id").
			StorageKey("idx_sys_act_store_store"),
	}
}
