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

// RptReport 检测报告记录表(sys_rpt_reports,计划 805779 任务 0003)。
// 一版本一行(RPT-R01):重新生成不覆盖旧版本,新起一行版本+1,历史全留(RD-08 永久保留)。
// ⚠️ 关系(subject_id/activity_id)在 service 层组装,不建 ent edges(对齐 QUE/DAT 范式);
// tenant_id 由 service/repo 显式写入(worker 走 SystemViewer,TenantPrivacy 不自动注入);
// 建行必须走 repo 的 subject 行锁临界区(设计 §2.3 DR-03),禁绕过 repo 直插。
type RptReport struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (RptReport) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_rpt_reports",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("检测报告记录表"),
	}
}

// Fields 业务字段(设计文档 §2.2 逐项对应)。
func (RptReport) Fields() []ent.Field {
	return []ent.Field{
		// 受试记录 ID(逻辑 FK→sys_dat_subjects.id)
		field.Uint32("subject_id").
			Comment("受试记录ID(逻辑FK→sys_dat_subjects.id)"),

		// 活动 ID(冗余自受试记录,检索用;存量受试记录该列可空故同为可空)
		field.Uint32("activity_id").
			Optional().
			Nillable().
			Comment("活动ID(冗余,检索用)"),

		// 场次编码(冗余,列表主查询条件)
		field.String("activity_code").
			NotEmpty().
			MaxLen(50).
			Comment("场次编码(冗余,列表主查询条件)"),

		// 版本号(同一受试记录内自增,RPT-R01)
		field.Uint32("version").
			Default(1).
			Comment("版本号(同记录内自增)"),

		// 报告版本状态(三态,DR-02:对外仅"生成中/已生成/生成失败")
		field.Enum("status").
			NamedValues(
				"Generating", "GENERATING",
				"Succeeded", "SUCCEEDED",
				"Failed", "FAILED",
			).
			Default("GENERATING").
			Comment("版本状态(GENERATING/SUCCEEDED/FAILED)"),

		// 自动重试计数(≥3 置 FAILED,设计 §3.2 步骤 F)
		field.Uint32("retry_count").
			Default(0).
			Comment("自动重试计数"),

		// 失败原因(可读,AC-08)
		field.String("error_message").
			Optional().
			Default("").
			MaxLen(2000).
			Comment("失败原因"),

		// MinIO 产物桶名(逻辑桶 reports,RPT-R40)
		field.String("storage_bucket").
			Optional().
			Default("").
			MaxLen(100).
			Comment("MinIO桶名"),

		// MinIO 产物对象键:{activity_code}/{subject_no}/v{version}.pdf(版本确定,重试幂等覆盖,DR-05)
		field.String("storage_key").
			Optional().
			Default("").
			MaxLen(255).
			Comment("MinIO对象键(含版本,重试幂等覆盖)"),

		// 产物文件名:{subject_no}_{activity_code}_v{version}.pdf(RPT-R25)
		field.String("file_name").
			Optional().
			Default("").
			MaxLen(255).
			Comment("产物文件名"),

		// 产物字节数(RPT-R42 ≤10MB 校验留痕)
		field.Uint32("file_size").
			Default(0).
			Comment("产物字节数"),

		// 总体结论是否异常(NULL=未判定/数据不足;FOL/HOM 后续消费的过滤列,RPT-R41/DR-06)
		field.Bool("is_abnormal").
			Optional().
			Nillable().
			Comment("总体结论是否异常(NULL=未判定)"),

		// 结论快照 JSON:{verdict,kinds,thresholds,perKind}(判定阈值随快照留痕,OQ-4 可追溯)。
		// ⚠️ ent 按缩略词生成 Go 字段 ConclusionJSON,与 pb 的 ConclusionJson 不匹配,
		// copier tag 显式改名对齐(RR-MAP-01 同类,export_task.filter_json 先例)。
		field.String("conclusion_json").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			StructTag(`json:"conclusion_json,omitempty" copier:"ConclusionJson"`).
			Comment("结论快照JSON(含阈值留痕)"),

		// 触发方式(AUTO=完成检测自动/MANUAL=主办方手动)
		field.Enum("trigger_type").
			NamedValues(
				"Auto", "AUTO",
				"Manual", "MANUAL",
			).
			Default("AUTO").
			Comment("触发方式(AUTO/MANUAL)"),

		// 手动触发人 ID(AUTO 为 NULL;worker 以系统身份运行,OperatorID mixin 不可靠故显式落列)
		field.Uint32("trigger_user_id").
			Optional().
			Nillable().
			Comment("手动触发人ID(AUTO为NULL)"),

		// 生成完成时间(成功/失败均写)
		field.Time("finished_at").
			Optional().
			Nillable().
			Comment("生成完成时间"),
	}
}

// Mixin 主键/时间审计/操作人/多租户(四件套,同 dat_export_task)。
func (RptReport) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Edges 无实体关系(逻辑 FK service 层组装)。
func (RptReport) Edges() []ent.Edge {
	return nil
}

// Indexes 版本唯一 + 列表/历史查询。
func (RptReport) Indexes() []ent.Index {
	return []ent.Index{
		// 版本唯一:并发分配版本号的 DB 兜底(设计 §2.3)
		index.Fields("subject_id", "version").
			Unique().
			StorageKey("uix_rpt_reports_subject_version"),
		// RPT-R20 列表按场次批量取报告
		index.Fields("tenant_id", "activity_code").
			StorageKey("idx_rpt_reports_tenant_activity"),
		// 版本历史/最新版本查询
		index.Fields("subject_id").
			StorageKey("idx_rpt_reports_subject_id"),
	}
}
