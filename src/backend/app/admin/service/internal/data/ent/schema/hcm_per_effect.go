// 人事受理与生效沿用平台账套和修订，业务来源在企业内去重。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// perSourceFields 同一原始业务行只有一个企业内身份，内容版本另记。
func perSourceFields() []ent.Field {
	return append(hcmBookFields(),
		field.Int64("revision_id").Positive().Immutable().Comment("办理修订"),
		hcmText("source_system", "业务来源系统", 64),
		hcmText("source_kind", "业务类别", 24),
		hcmText("source_key", "原始业务行或义务", 128),
		hcmText("source_version", "来源核准版本", 64),
		hcmText("digest", "规范化内容摘要", 64),
	)
}

// HcmPerClaim 在办来源登记，阻止不同账套同时办理同一业务行。
type HcmPerClaim struct{ ent.Schema }

// Annotations 映射来源受理记录。
func (HcmPerClaim) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_claim", "人事业务来源登记")
}

// Fields 用状态和结束时间标记采用或有据释放。
func (HcmPerClaim) Fields() []ent.Field {
	cols := append(perSourceFields(), hcmVersioned()...)
	return append(cols,
		hcmText("state", "在办、已采用或已释放", 24),
		field.Time("closed_at").Optional().Nillable().Comment("采用或释放时刻"),
	)
}

// Indexes 在办防重不受办理账套、版本和请求号变化影响。
func (HcmPerClaim) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		hcmUniqueWhere("ux_per_claim_open", "state = 'OPEN'", "tenant_id", "source_system", "source_kind", "source_key"),
		index.Fields("tenant_id", "book_id", "revision_id", "source_system", "source_kind", "source_key").Unique().StorageKey("ux_per_claim_revision"),
	)
}

// HcmPerEffect 记录每项已采用业务来源及其执行回执。
type HcmPerEffect struct{ ent.Schema }

// Annotations 映射企业内的采用结果。
func (HcmPerEffect) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_effect", "人事来源生效结果")
}

// Fields 一条执行指令可以覆盖多项来源。
func (HcmPerEffect) Fields() []ent.Field {
	return append(perSourceFields(),
		field.Int64("execution_id").Positive().Immutable().Comment("生效指令"),
		hcmText("result_ref", "受控结果引用", 128),
		field.Time("applied_at").Immutable().Comment("事实生效时刻"),
	)
}

// Indexes 采用版本在企业范围唯一，允许同企业跨账套按权回查。
func (HcmPerEffect) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "source_system", "source_kind", "source_key", "source_version").Unique().StorageKey("ux_per_effect_source"),
		index.Fields("tenant_id", "book_id", "revision_id").StorageKey("ix_per_effect_revision"),
		index.Fields("tenant_id", "book_id", "execution_id").StorageKey("ix_per_effect_execution"),
	)
}

// HcmPerChange 以受控前后像引用串联受理、审批和事实版本。
type HcmPerChange struct{ ent.Schema }

// Annotations 映射人事事实变更。
func (HcmPerChange) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_change", "人事事实变更")
}

// Fields 原始敏感信息不进入审计表。
func (HcmPerChange) Fields() []ent.Field {
	return append(hcmBookFields(),
		field.Int64("command_id").Positive().Immutable().Comment("本次受理"),
		field.Int64("revision_id").Positive().Optional().Nillable().Comment("需要审批时的办理修订"),
		hcmText("object_kind", "变更对象类别", 24),
		field.Int64("object_id").Positive().Immutable().Comment("变更对象编号"),
		field.Int64("object_version").Positive().Immutable().Comment("结果版本"),
		hcmOptionalText("before_ref", "受控前像", 128),
		hcmText("after_ref", "受控后像", 128),
		field.Int64("event_id").Positive().Immutable().Comment("业务审计事件"),
	)
}

// Indexes 同一事实版本只有一份原件索引。
func (HcmPerChange) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "object_kind", "object_id", "object_version").Unique().StorageKey("ux_per_change_version"),
		index.Fields("tenant_id", "book_id", "revision_id", "id").StorageKey("ix_per_change_revision"),
	)
}

// HcmPerAccessLink 标识某次雇佣实际授予或承接的权限来源。
type HcmPerAccessLink struct{ ent.Schema }

// Annotations 映射雇佣与授权关联。
func (HcmPerAccessLink) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_access_link", "雇佣授权依据")
}

// Fields 仅以原始记录及核准证明确认授权归属。
func (HcmPerAccessLink) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		field.Int64("employment_id").Positive().Immutable().Comment("授权依据雇佣"),
		hcmText("kind", "角色分配、个人直授或委托", 24),
		field.Int64("grant_row_id").Positive().Immutable().Comment("原授权记录"),
		field.Int64("command_id").Positive().Immutable().Comment("授予命令"),
		hcmText("proof_ref", "经核实的授予依据", 128),
		field.Time("ended_at").Optional().Nillable().Comment("授权关联结束时刻"),
	)
}

// Indexes 按同一账套的授予来源反查受影响的雇佣。
func (HcmPerAccessLink) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "employment_id", "kind", "grant_row_id").Unique().StorageKey("ux_per_access_origin"),
		index.Fields("tenant_id", "book_id", "kind", "grant_row_id", "ended_at").StorageKey("ix_per_access_active"),
	)
}

// HcmPerHandoff 将下游交接与事实办理分离，按原编号回查。
type HcmPerHandoff struct{ ent.Schema }

// Annotations 映射尚待投递或核验的人事交接。
func (HcmPerHandoff) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_handoff", "人事业务交接")
}

// Fields 工作项只保存受控明细引用，补差另立指令并关联原项。
func (HcmPerHandoff) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols,
		field.Int64("revision_id").Positive().Immutable().Comment("业务修订"),
		field.Int64("employment_id").Positive().Optional().Nillable().Comment("目标雇佣"),
		hcmText("kind", "交接对象", 24),
		hcmText("source_item", "来源项目", 128),
		hcmText("period_key", "业务期间", 64),
		hcmText("owner_key", "责任人或受控队列", 64),
		// 重试沿用同号，回执与前件均可追溯。
		hcmText("instruction_key", "稳定交接号", 128),
		hcmText("state", "投递与核验状态", 24),
		hcmText("payload_ref", "受控明细引用", 128),
		hcmOptionalText("receipt_ref", "已确认回执", 128),
		field.Int64("prior_id").Positive().Optional().Nillable().Comment("原交接事项"),
		field.Int32("attempt").NonNegative().Default(0).Comment("尝试次数"),
		field.Time("next_check_at").Optional().Nillable().Comment("下次核验时刻"),
	)
	return append(cols, perHandoffFormat()...)
}

// perHandoffFormat 将逐日事项及实际单发依据分列，原月件不补写来源。
func perHandoffFormat() []ent.Field {
	return []ent.Field{
		field.String("format_code").NotEmpty().MaxRuneLen(24).SchemaType(hcmVarchar(24)).Default("LEGACY").Comment("月件或逐日格式"),
		perOptionalRef("followup_id", "逐日来源事项"),
		perOptionalRef("paid_basis_id", "已确认的实际单发依据"),
	}
}

// Indexes 同一指令只确认一笔业务义务，一个修订不能换号重复投递。
func (HcmPerHandoff) Indexes() []ent.Index {
	return append(perBookRefs("handoff", "paid_basis_id"),
		hcmUniqueWhere("ux_per_handoff_followup", "followup_id IS NOT NULL", "tenant_id", "followup_id"),
		hcmUniqueWhere("ux_per_handoff_prior", "format_code = 'PER_DAY' AND prior_id IS NOT NULL", "tenant_id", "book_id", "prior_id"),
		index.Fields("tenant_id", "book_id", "employment_id", "period_key", "kind").StorageKey("ix_per_handoff_period"),
		index.Fields("tenant_id", "instruction_key").Unique().StorageKey("ux_per_handoff_number"),
		index.Fields("tenant_id", "book_id", "revision_id", "kind", "source_item", "period_key").Unique().StorageKey("ux_per_handoff_item"),
		index.Fields("tenant_id", "book_id", "state", "next_check_at", "id").StorageKey("ix_per_handoff_check"),
	)
}
