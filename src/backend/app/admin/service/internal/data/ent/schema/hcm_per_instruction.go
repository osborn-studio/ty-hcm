// 指令代次、访问授权依据和离职截止按版本留存，跨表归属和库内检查由统一迁移试装。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerInstruction 保存执行的指令代次，未封代次驱动排程和手动确认。
type HcmPerInstruction struct{ ent.Schema }

// Annotations 规定指令代次的物理表名。
func (HcmPerInstruction) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_instruction", "人事指令代次")
}

// Fields 指令引用执行和可选的改动执行，摘要绑定原批准与改期依据。
func (HcmPerInstruction) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		field.Int64("execution_id").Positive().Comment("所属执行"),
		field.Int64("generation").Positive().Comment("指令代次"),
		perOptionalRef("amend_id", "已落实的改动执行"),
		hcmDate("effective_day", "所属地有效日", false),
		field.Time("due_at").Comment("最早执行时刻"),
		perOptionalRef("inspection_id", "亲验记录"),
		hcmText("input_digest", "冻结输入摘要", 64),
		hcmText("basis_digest", "依据摘要", 64),
		// 受阻时指向同修订本代当前证据，封存后旧代不再驱动执行。
		perOptionalRef("current_block_id", "当前受阻证据"),
		field.Time("sealed_at").Optional().Nillable().Comment("封存时刻"),
	)
}

// Indexes 同一执行各代次唯一，每执行仅一条未封，关联列按企业账套反查。
func (HcmPerInstruction) Indexes() []ent.Index {
	keys := perBookRefs("instruction", "execution_id", "amend_id", "inspection_id", "current_block_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "execution_id", "generation").Unique().StorageKey("ux_per_instruction_generation"),
		hcmUniqueWhere("ux_per_instruction_amend", "amend_id IS NOT NULL", "tenant_id", "book_id", "amend_id"),
		hcmUniqueWhere("ux_per_instruction_open", "sealed_at IS NULL", "tenant_id", "book_id", "execution_id"),
		index.Fields("tenant_id", "book_id", "due_at", "sealed_at").StorageKey("ix_per_instruction_due"),
	)
}

// HcmPerGrantBasis 在原授权账套记载访问授权的来源、绑定和有效区间。
type HcmPerGrantBasis struct{ ent.Schema }

// Annotations 规定授权依据的物理表名。
func (HcmPerGrantBasis) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_grant_basis", "访问授权依据")
}

// Fields 授权依据逐一列明核准来源，工作型必须带雇佣授权链接。
func (HcmPerGrantBasis) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		hcmText("kind", "核准来源类别", 24),
		field.Int64("grant_row_id").Positive().Comment("原授权记录"),
		hcmText("source_key", "来源稳定键", 64),
		field.Int64("binding_id").Positive().Comment("授权绑定"),
		perOptionalRef("access_link_id", "雇佣授权链接"),
		hcmText("proof_ref", "经核实的授予依据", 128),
		field.Time("start_at").Comment("授权开始时刻"),
		// 工作型来源必须带链接，独立来源须正面证明，库内检查由统一迁移试装。
		field.Time("end_at").Optional().Nillable().Comment("授权失效时刻"),
		hcmText("state", "来源核实状态", 24),
	)
}

// Indexes 同一授权同一来源同一开始时刻唯一，关联列按企业账套反查，区间按绑定和失效时刻扫描。
func (HcmPerGrantBasis) Indexes() []ent.Index {
	keys := perBookRefs("grant_basis", "grant_row_id", "binding_id", "access_link_id", "proof_ref", "source_key")
	return append(keys,
		index.Fields("tenant_id", "book_id", "kind", "grant_row_id", "source_key", "start_at").Unique().StorageKey("ux_per_grant_basis_source"),
		index.Fields("tenant_id", "book_id", "binding_id", "end_at").StorageKey("ix_per_grant_basis_window"),
	)
}

// HcmPerExitCurrent 保存雇佣历次离职截止，未关闭行按企业唯一。
type HcmPerExitCurrent struct{ ent.Schema }

// Annotations 规定离职截止的物理表名。
func (HcmPerExitCurrent) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_exit_current", "离职截止")
}

// Fields 截止引用批准修订和本表前件，截止日变更时升代并保留历次截止日。
func (HcmPerExitCurrent) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		field.Int64("employment_id").Positive().Comment("所属雇佣"),
		field.Int64("revision_id").Positive().Comment("截止依据修订"),
		field.Int64("approval_id").Positive().Comment("批准修订"),
		perOptionalRef("prior_id", "本表前件"),
		hcmDate("last_day", "最后工作日", false),
		field.Int64("submit_binding_id").Positive().Comment("提交绑定"),
		// 未关闭以关闭时刻为空判断，截止代次默认 1，变更时逐版升代。
		field.Time("cut_at").Optional().Nillable().Comment("实际收权时刻"),
		hcmText("state", "截止状态", 24),
		field.Time("closed_at").Optional().Nillable().Comment("关闭时刻"),
		field.Int64("cutoff_epoch").Positive().Default(1).Comment("截止代次"),
		hcmOptionalText("cut_key", "停权指令键", 128),
	)
}

// Indexes 同一雇佣仅一条待确认截止，同一修订一条，关联列按企业账套反查。
func (HcmPerExitCurrent) Indexes() []ent.Index {
	keys := perBookRefs("exit_current", "employment_id", "revision_id", "approval_id", "prior_id", "submit_binding_id", "cut_key")
	return append(keys,
		// 同一企业按待确认状态限制，已确认历史不占用新修订。
		hcmUniqueWhere("ux_per_exit_current_open", "state = 'PENDING'", "tenant_id", "employment_id"),
		index.Fields("tenant_id", "book_id", "revision_id").Unique().StorageKey("ux_per_exit_current_revision"),
		index.Fields("tenant_id", "book_id", "state", "last_day").StorageKey("ix_per_exit_current_state"),
	)
}
