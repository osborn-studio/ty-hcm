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

// SubjectAnswer 受试者答卷表(sys_dat_subject_answers)。
// 终态表:INSERT once 永不 UPDATE 业务字段(无 status/lock_version);
// 幂等/防重复靠 Redis dedup + (subject_id,questionnaire_id) 唯一索引。
type SubjectAnswer struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (SubjectAnswer) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_dat_subject_answers",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("受试者答卷表"),
	}
}

// Fields 业务字段。
func (SubjectAnswer) Fields() []ent.Field {
	return []ent.Field{
		// 受试者签到记录(逻辑 FK→sys_dat_subjects.id,RESTRICT)
		field.Uint32("subject_id").
			Comment("受试者签到记录ID"),

		// 冗余自 subject(便于 D-06 跨表 EXISTS 聚合,免 JOIN)
		field.Uint32("activity_id").
			Optional().
			Nillable().
			Comment("活动ID(冗余,D-06聚合用)"),

		// 冗余自 subject(同上)
		field.String("activity_code").
			Optional().
			Nillable().
			Comment("活动编码(冗余,D-06聚合用)"),

		// 问卷(逻辑 FK→sys_que_questionnaires.id)
		field.Uint32("questionnaire_id").
			Comment("问卷ID"),

		// 答卷锚定的结构版本号(提交时问卷当前 struct_version,QUE 快照对齐依据)
		field.Uint32("struct_version").
			Comment("答卷锚定的结构版本号"),

		// 答卷明细 JSON:[{itemId,problemId,questionType,value}](按 struct_version 快照存入,≤256KB)
		field.String("answers_payload").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			Comment("答卷明细JSON(按struct_version快照)"),

		// 提交时 scoring_rules 快照(计分执行依据,保证历史可复算)
		field.String("scoring_rules_snapshot").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			Comment("计分规则快照JSON"),

		// 服务端计算总分(int64 防溢出,计分禁用/异常兜底为 0)
		field.Int64("total_score").
			Default(0).
			Comment("服务端计算总分"),

		// 命中的健康等级 code(匹配落空/计分禁用⇒空)
		field.String("level_code").
			Optional().
			Nillable().
			Comment("健康等级code"),

		// 等级中文名
		field.String("level_name").
			Optional().
			Nillable().
			Comment("等级中文名"),

		// 等级建议文案(输出前端前转义防 XSS)
		field.String("advice").
			Optional().
			Nillable().
			Comment("等级建议文案"),

		// 分流路由(good/doctor,服务端按 level.code 固定映射写入)
		field.String("next_route").
			Optional().
			Nillable().
			Comment("分流路由(good/doctor)"),

		// 幂等键(X-Client-Request-Id,UUID v4;主通道是 Redis SETNX,本列冗余追溯)
		field.String("client_request_id").
			Optional().
			Nillable().
			Comment("幂等键(UUID v4,冗余追溯)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户。
func (SubjectAnswer) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Indexes 防重复答卷 + 跨表聚合 + 租户。
func (SubjectAnswer) Indexes() []ent.Index {
	return []ent.Index{
		// 防重复答卷 DB 强保证(一受试者对一问卷仅一份)
		index.Fields("subject_id", "questionnaire_id").
			Unique().
			StorageKey("uix_sys_dat_answers_subject_q"),
		// 跨表聚合:D-06 的 EXISTS(... WHERE questionnaire_id=...)
		index.Fields("questionnaire_id").
			StorageKey("idx_sys_dat_answers_questionnaire"),
		// 跨表聚合:D-06 的 EXISTS(... WHERE activity_id=...)
		index.Fields("activity_id").
			StorageKey("idx_sys_dat_answers_activity"),
		// 租户维度聚合
		index.Fields("tenant_id").
			StorageKey("idx_sys_dat_answers_tenant_id"),
	}
}
