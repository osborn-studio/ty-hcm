package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ProblemTagRelation 问题-标签关联表(sys_que_problem_tag_rel)。
// ⚠️ 必须挂 TenantID:GET /problem-tags/{tagId}/problems 反查须经 TenantPrivacy 过滤,
// 否则跨租户标签泄漏(参照 role_permission.go 关联表惯例,无 ent edges,关系在 service 层组装)。
type ProblemTagRelation struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (ProblemTagRelation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_que_problem_tag_rel",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("问题与标签关联表"),
	}
}

// Fields 业务字段(关联列显式声明,不靠 ent edges)。
func (ProblemTagRelation) Fields() []ent.Field {
	return []ent.Field{
		// 问题ID(关联 sys_que_problems.id,删除问题时 service 层级联清理)
		field.Uint32("problem_id").
			Comment("问题ID(关联sys_que_problems.id)"),

		// 标签ID(关联 sys_que_problem_tags.id,删除标签时 service 层级联清理)
		field.Uint32("tag_id").
			Comment("标签ID(关联sys_que_problem_tags.id)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户(反查隔离必需)。
func (ProblemTagRelation) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Indexes 防重复打标 + 租户内按标签反查问题(QUE-03)。
func (ProblemTagRelation) Indexes() []ent.Index {
	return []ent.Index{
		// 防重复打标
		index.Fields("tenant_id", "problem_id", "tag_id").
			Unique().
			StorageKey("uix_sys_que_problem_tag_rel_tenant"),
		// 租户内按标签反查问题
		index.Fields("tenant_id", "tag_id").
			StorageKey("idx_sys_que_problem_tag_rel_tenant_tag"),
	}
}
