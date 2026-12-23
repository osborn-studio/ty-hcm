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

// ActTestComboSnapshot 测试组合快照表 Schema（ACT 模块 BR-01，设计 §2.4）。
// 发布时深拷贝固化的测试组合内容（1:1 关联活动）；结构与问卷快照一致，source_id→tst_test_combos。
type ActTestComboSnapshot struct {
	ent.Schema
}

func (ActTestComboSnapshot) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_act_test_combo_snapshots",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("活动测试组合快照表（发布时深拷贝）"),
	}
}

func (ActTestComboSnapshot) Fields() []ent.Field {
	return []ent.Field{
		// 活动 ID（1:1）
		field.Uint32("activity_id").
			Comment("活动ID（1:1唯一）"),

		// 来源测试组合 ID（可追溯，ACT-R18）
		field.Uint32("source_id").
			Comment("来源测试组合ID（逻辑FK→tst_test_combos，可追溯）"),

		// 来源结构版本号
		field.Uint32("source_struct_version").
			Comment("来源组合版本（快照锚定版本）"),

		// 深拷贝完整内容（jsonb；写入经 nillableJSON 归一空串，RR-JSON-01）
		field.String("content").
			Comment("组合深拷贝内容（JSON：条目/条目-XML映射/命名空间前缀/执行顺序/复杂XML配置）").
			SchemaType(map[string]string{
				dialect.MySQL:    "json",
				dialect.Postgres: "jsonb",
			}).
			Optional().
			Nillable(),

		// 快照时间（= 发布时间）
		field.Time("snapshot_at").
			Comment("快照生成时间（=发布时间）").
			Optional().
			Nillable(),

		// 快照操作人（= 发布人）
		field.Uint32("snapshot_by").
			Comment("快照操作人（=发布人）").
			Optional().
			Nillable(),
	}
}

// Mixin 自增主键 + 时间审计 + 操作人 + 租户
func (ActTestComboSnapshot) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

func (ActTestComboSnapshot) Indexes() []ent.Index {
	return []ent.Index{
		// activity_id 唯一（1:1，每活动一份组合快照）
		index.Fields("activity_id").
			Unique().
			StorageKey("uix_sys_act_csnapshot_activity"),
	}
}
