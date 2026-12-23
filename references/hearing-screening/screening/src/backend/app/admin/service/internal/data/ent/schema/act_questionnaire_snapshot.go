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

// ActQuestionnaireSnapshot 问卷快照表 Schema（ACT 模块 BR-01，设计 §2.3）。
// 发布时深拷贝固化的问卷内容（1:1 关联活动）；快照不可修改，随活动归档永久保留。
type ActQuestionnaireSnapshot struct {
	ent.Schema
}

func (ActQuestionnaireSnapshot) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_act_questionnaire_snapshots",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("活动问卷快照表（发布时深拷贝）"),
	}
}

func (ActQuestionnaireSnapshot) Fields() []ent.Field {
	return []ent.Field{
		// 活动 ID（1:1）
		field.Uint32("activity_id").
			Comment("活动ID（1:1唯一）"),

		// 来源问卷 ID（可追溯，ACT-R18）
		field.Uint32("source_id").
			Comment("来源问卷ID（逻辑FK→sys_que_questionnaires，可追溯）"),

		// 来源结构版本号（快照锚定的问卷版本）
		field.Uint32("source_struct_version").
			Comment("来源问卷 struct_version（快照锚定版本）"),

		// 深拷贝完整内容（jsonb；写入经 nillableJSON 归一空串，RR-JSON-01）
		field.String("content").
			Comment("问卷深拷贝内容（JSON：题目/选项/必答/顺序/题型/图像OSS地址引用，ID原值保留）").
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
func (ActQuestionnaireSnapshot) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

func (ActQuestionnaireSnapshot) Indexes() []ent.Index {
	return []ent.Index{
		// activity_id 唯一（1:1，每活动一份问卷快照）
		index.Fields("activity_id").
			Unique().
			StorageKey("uix_sys_act_qsnapshot_activity"),
	}
}
