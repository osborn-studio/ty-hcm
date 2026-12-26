// 固定审批、单据、执行、回执与审计。
package schema

import (
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmFlowRule 固定表单审批版本。
type HcmFlowRule struct{ ent.Schema }

// Annotations 指定固定表单审批版本的物理表。
func (HcmFlowRule) Annotations() []schema.Annotation {
	return hcmTable("hcm_flow_rule", "固定表单审批版本")
}

// Fields 定义固定表单审批版本的列。
func (HcmFlowRule) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, hcmWindow()...)
	return append(cols,
		hcmText("rule_key", "规则编号", 64),
		field.Int32("revision_no").Positive().Default(1).Comment("发布版本"),
		hcmText("company_key", "公司标识", 64),
		hcmText("business_code", "业务事项", 64),
		hcmText("form_key", "固定表单", 64),
		hcmJSON("scope_spec", "适用范围"),
		hcmJSON("nodes", "有序节点"),
		// 固定表单审批版本的其余属性。
		hcmPlatform("published_by", "发布人账号"),
		hcmMoment("published_at", "发布时间"),
	)
}

// Indexes 保证固定表单审批版本唯一性并支持范围检索。
func (HcmFlowRule) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "rule_key", "revision_no").Unique().StorageKey("ux_hcm_flow_rule_1"),
		index.Fields("tenant_id", "book_id", "company_key", "business_code", "form_key", "valid_from").StorageKey("ix_hcm_flow_rule_2"),
	)
}

// HcmCase 原单与当前修订。
type HcmCase struct{ ent.Schema }

// Annotations 指定原单与当前修订的物理表。
func (HcmCase) Annotations() []schema.Annotation {
	return hcmTable("hcm_case", "原单与当前修订")
}

// Fields 定义原单与当前修订的列。
func (HcmCase) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmText("business_code", "业务类型", 64),
		hcmText("object_key", "原单稳定标识", 64),
		hcmText("company_key", "公司标识", 64),
		field.Int32("current_no").Positive().Default(1).Comment("当前修订号"),
		field.Int64("correction_of_id").Positive().Optional().Nillable().Comment("生效后更正的原单"),
	)
}

// Indexes 保证原单与当前修订唯一性并支持范围检索。
func (HcmCase) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "business_code", "object_key").Unique().StorageKey("ux_hcm_case_1"),
		index.Fields("tenant_id", "book_id", "company_key", "business_code", "updated_at", "id").StorageKey("ix_hcm_case_2"),
		index.Fields("tenant_id", "book_id", "correction_of_id").StorageKey("ix_hcm_case_3"),
	)
}

// HcmRevision 草稿和冻结修订。
type HcmRevision struct{ ent.Schema }

// Annotations 指定草稿和冻结修订的物理表。
func (HcmRevision) Annotations() []schema.Annotation {
	return hcmTable("hcm_revision", "草稿和冻结修订")
}

// Fields 定义草稿和冻结修订的列。
func (HcmRevision) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols, hcmRevisionColumns()...)
}

// hcmRevisionColumns 草稿和冻结修订业务字段。
func hcmRevisionColumns() []ent.Field {
	cols := []ent.Field{}
	cols = append(cols,
		field.Int64("case_id").Positive().Comment("所属原单"),
		field.Int32("revision_no").Positive().Comment("业务修订号"),
		field.Int64("previous_id").Positive().Optional().Nillable().Comment("上一修订"),
		hcmPlatform("owner_member_id", "经办成员"),
		field.Int64("owner_binding_id").Positive().Comment("经办身份"),
		hcmOptionalText("subject_key", "作用对象", 64),
		hcmDate("business_date", "业务日期", true),
	)
	return append(cols, hcmRevisionDetails()...)
}

// hcmRevisionDetails 送审快照及审批进度。
func hcmRevisionDetails() []ent.Field {
	return []ent.Field{
		field.Time("effective_at").Optional().Nillable().Comment("预计执行时刻"),
		hcmText("form_key", "表单标识", 64),
		hcmText("form_version", "表单版本", 64),
		hcmJSON("payload", "受控字段与来源"),
		field.Int64("flow_rule_id").Positive().Optional().Nillable().Comment("冻结流程"),
		field.JSON("snapshot", json.RawMessage{}).Optional().Comment("冻结依据"),
		field.Time("submitted_at").Optional().Nillable().Comment("送审时间"),
		// 草稿和冻结修订的其余属性。
		field.Int64("submitter_binding_id").Positive().Optional().Nillable().Comment("提交身份"),
		hcmOptionalText("accept_no", "受理号", 64),
		hcmDefault("approval_state", "审批状态", "DRAFT"),
		field.Int32("current_step").Positive().Optional().Nillable().Comment("当前节点序号"),
		hcmOptionalText("issue_code", "受阻原因", 64),
		field.Time("issue_at").Optional().Nillable().Comment("受阻时刻"),
		field.Time("decided_at").Optional().Nillable().Comment("决定时刻"),
		hcmOptionalText("decision_reason", "决定原因", 500),
	}
}

// Indexes 保证草稿和冻结修订唯一性并支持范围检索。
func (HcmRevision) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "case_id", "revision_no").Unique().StorageKey("ux_hcm_revision_1"),
		index.Fields("tenant_id", "book_id", "case_id", "id").Unique().StorageKey("ux_hcm_revision_2"),
		index.Fields("tenant_id", "book_id", "case_id", "previous_id").StorageKey("ix_hcm_revision_3"),
		index.Fields("tenant_id", "book_id", "owner_member_id", "approval_state", "updated_at", "id").StorageKey("ix_hcm_revision_4"),
		index.Fields("tenant_id", "book_id", "flow_rule_id", "approval_state").StorageKey("ix_hcm_revision_5"),
		index.Fields("owner_binding_id").StorageKey("ix_hcm_revision_6"),
		index.Fields("submitter_binding_id").StorageKey("ix_hcm_revision_7"),
		hcmUniqueWhere("ux_hcm_rev_prev", "previous_id IS NOT NULL", "tenant_id", "book_id", "previous_id"),
		hcmUniqueWhere("ux_hcm_rev_accept", "accept_no IS NOT NULL", "tenant_id", "book_id", "accept_no"),
	)
}

// HcmFileRef 受限文件关联。
type HcmFileRef struct{ ent.Schema }

// Annotations 指定受限文件关联的物理表。
func (HcmFileRef) Annotations() []schema.Annotation {
	return hcmTable("hcm_file_ref", "受限文件关联")
}

// Fields 定义受限文件关联的列。
func (HcmFileRef) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("revision_id").Positive().Comment("所属修订"),
		hcmText("slot_key", "附件位置或结果用途", 64),
		hcmPlatform("file_id", "平台文件标识"),
		hcmText("file_version", "文件版本", 64),
		hcmDigest("content_digest", "内容校验摘要"),
		hcmJSON("coverage", "授权覆盖范围"),
		field.Time("removed_at").Optional().Nillable().Comment("草稿移除时刻"),
	)
}

// Indexes 保证受限文件关联唯一性并支持范围检索。
func (HcmFileRef) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "revision_id", "slot_key", "file_id", "file_version").Unique().StorageKey("ux_hcm_file_ref_1"),
		index.Fields("tenant_id", "book_id", "file_id", "revision_id").StorageKey("ix_hcm_file_ref_2"),
	)
}

// HcmTask 审批任务与指派代次。
type HcmTask struct{ ent.Schema }

// Annotations 指定审批任务与指派代次的物理表。
func (HcmTask) Annotations() []schema.Annotation {
	return hcmTable("hcm_task", "审批任务与指派代次")
}

// Fields 定义审批任务与指派代次的列。
func (HcmTask) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols, hcmTaskColumns()...)
}

// hcmTaskColumns 审批任务与指派代次业务字段。
func hcmTaskColumns() []ent.Field {
	cols := []ent.Field{}
	cols = append(cols,
		field.Int64("revision_id").Positive().Comment("所属修订"),
		field.Int32("step_no").Positive().Comment("节点序号"),
		field.Int32("generation").Positive().Default(1).Comment("指派代次"),
		hcmText("node_code", "节点标识", 64),
		hcmOptionalPlatform("role_id", "角色节点引用"),
		hcmOptionalPlatform("principal_member_id", "应办成员"),
		hcmOptionalPlatform("assignee_member_id", "实办成员"),
	)
	return append(cols, hcmTaskDetails()...)
}

// hcmTaskDetails 指派结果与处置信息。
func hcmTaskDetails() []ent.Field {
	return []ent.Field{
		field.Int64("assignee_binding_id").Positive().Optional().Nillable().Comment("实办身份"),
		field.Int64("delegation_id").Positive().Optional().Nillable().Comment("委托依据"),
		hcmJSON("resolution", "解析依据"),
		hcmText("state", "任务状态", 24),
		hcmOptionalText("issue_code", "受阻原因", 64),
		hcmOptionalPlatform("handled_by", "处置账号"),
		field.Time("handled_at").Optional().Nillable().Comment("处置时刻"),
		// 审批任务与指派代次的其余属性。
		hcmOptionalText("reason", "退回或关闭原因", 500),
		// 指定人仍是默认行为，池化资格仅在人事流程另行核准。
		field.Bool("pool_mode").Default(false).Comment("是否按人事候选池办理"),
	}
}

// Indexes 保证审批任务与指派代次唯一性并支持范围检索。
func (HcmTask) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "revision_id", "step_no", "generation").Unique().StorageKey("ux_hcm_task_1"),
		index.Fields("tenant_id", "book_id", "assignee_member_id", "state", "created_at", "id").StorageKey("ix_hcm_task_2"),
		index.Fields("tenant_id", "book_id", "role_id", "state").StorageKey("ix_hcm_task_3"),
		index.Fields("tenant_id", "role_id").StorageKey("ix_hcm_task_4"),
		index.Fields("tenant_id", "book_id", "delegation_id").StorageKey("ix_hcm_task_5"),
		index.Fields("assignee_binding_id").StorageKey("ix_hcm_task_6"),
		hcmUniqueWhere("ux_hcm_task_live", "state IN ('OPEN','BLOCKED')", "tenant_id", "book_id", "revision_id"),
		hcmUniqueWhere("ux_hcm_task_decision", "state IN ('APPROVED','RETURNED')", "tenant_id", "book_id", "revision_id", "step_no"),
	)
}

// HcmExecution 唯一执行指令与回执。
type HcmExecution struct{ ent.Schema }

// Annotations 指定唯一执行指令与回执的物理表。
func (HcmExecution) Annotations() []schema.Annotation {
	return hcmTable("hcm_execution", "唯一执行指令与回执")
}

// Fields 定义唯一执行指令与回执的列。
func (HcmExecution) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols, hcmExecutionColumns()...)
}

// hcmExecutionColumns 唯一执行指令与回执业务字段。
func hcmExecutionColumns() []ent.Field {
	cols := []ent.Field{}
	cols = append(cols,
		field.Int64("revision_id").Positive().Comment("获批修订"),
		hcmText("instruction_key", "原指令号", 64),
		hcmText("handler_code", "处理方", 64),
		hcmText("effect_key", "唯一业务义务", 128),
		hcmDigest("input_digest", "冻结输入摘要"),
		field.Int64("initiator_binding_id").Positive().Comment("发起身份"),
		hcmText("executor_key", "执行身份", 64),
	)
	return append(cols, hcmExecutionDetails()...)
}

// hcmExecutionDetails 回查及终止证据。
func hcmExecutionDetails() []ent.Field {
	return []ent.Field{
		hcmDefault("state", "执行状态", "READY"),
		field.Time("due_at").Comment("最早执行时刻"),
		field.Int32("attempt_no").NonNegative().Default(0).Comment("实际尝试序号"),
		field.Time("next_check_at").Optional().Nillable().Comment("下次核对时刻"),
		field.Time("last_checked_at").Optional().Nillable().Comment("最近核对时刻"),
		hcmOptionalText("issue_code", "受阻原因", 64),
		hcmPlatform("owner_member_id", "跟进责任成员"),
		// 唯一执行指令与回执的其余属性。
		hcmOptionalText("evidence_ref", "未生效或封止依据", 64),
		field.Int64("terminate_command_id").Positive().Optional().Nillable().Comment("终止请求"),
		field.Time("terminate_requested_at").Optional().Nillable().Comment("终止意图登记时刻"),
		hcmOptionalText("receipt_key", "成功回执号", 128),
		hcmOptionalText("result_ref", "业务事实版本", 128),
		field.Time("finished_at").Optional().Nillable().Comment("生效或终止时刻"),
	}
}

// Indexes 保证唯一执行指令与回执唯一性并支持范围检索。
func (HcmExecution) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "revision_id").Unique().StorageKey("ux_hcm_execution_1"),
		index.Fields("tenant_id", "book_id", "instruction_key").Unique().StorageKey("ux_hcm_execution_2"),
		index.Fields("tenant_id", "book_id", "state", "next_check_at", "id").StorageKey("ix_hcm_execution_3"),
		index.Fields("tenant_id", "book_id", "state", "due_at", "id").StorageKey("ix_hcm_execution_4"),
		index.Fields("initiator_binding_id").StorageKey("ix_hcm_execution_5"),
		index.Fields("tenant_id", "book_id", "terminate_command_id").StorageKey("ix_hcm_execution_6"),
		hcmUniqueWhere("ux_hcm_exec_effect", "state <> 'TERMINATED'", "tenant_id", "book_id", "effect_key"),
		hcmUniqueWhere("ux_hcm_exec_receipt", "receipt_key IS NOT NULL", "tenant_id", "book_id", "handler_code", "receipt_key"),
	)
}

// HcmCommand 写请求受理结果。
type HcmCommand struct{ ent.Schema }

// Annotations 指定写请求受理结果的物理表。
func (HcmCommand) Annotations() []schema.Annotation {
	return hcmTable("hcm_command", "写请求受理结果")
}

// Fields 定义写请求受理结果的列。
func (HcmCommand) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	return append(cols,
		field.Int64("book_id").Positive().Optional().Nillable().Comment("业务账套"),
		hcmText("actor_key", "操作者与身份代次", 128),
		hcmText("action_code", "操作类型", 64),
		hcmText("object_key", "目标对象", 128),
		hcmText("request_key", "请求标识", 128),
		hcmDigest("request_digest", "输入摘要"),
		hcmText("trace_id", "追踪号", 64),
		// 写请求受理结果的其余属性。
		hcmText("outcome", "受理结果", 24),
		hcmText("result_ref", "业务结果引用", 128),
	)
}

// Indexes 保证写请求受理结果唯一性并支持范围检索。
func (HcmCommand) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "trace_id").StorageKey("ix_hcm_command_1"),
		index.Fields("tenant_id", "book_id", "id").Unique().StorageKey("ux_hcm_command_2"),
	}
}

// HcmEvent 业务审计与状态历史。
type HcmEvent struct{ ent.Schema }

// Annotations 指定业务审计与状态历史的物理表。
func (HcmEvent) Annotations() []schema.Annotation {
	return hcmTable("hcm_event", "业务审计与状态历史")
}

// Fields 定义业务审计与状态历史的列。
func (HcmEvent) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	return append(cols, hcmEventColumns()...)
}

// hcmEventColumns 业务审计与状态历史业务字段。
func hcmEventColumns() []ent.Field {
	cols := []ent.Field{}
	return append(cols,
		field.Int64("book_id").Positive().Optional().Nillable().Comment("业务账套"),
		field.Int64("command_id").Positive().Optional().Nillable().Comment("对应写请求"),
		hcmText("trace_id", "追踪号", 64),
		hcmText("object_key", "目标对象", 128),
		hcmText("event_code", "事件类型", 64),
		hcmText("actor_key", "实际操作者", 128),
		hcmOptionalText("acting_for", "被代理身份", 128),
		// 业务审计与状态历史的其余属性。
		hcmOptionalText("executor_key", "执行身份", 64),
		field.Int64("previous_version").Positive().Optional().Nillable().Comment("变更前版本"),
		field.Int64("new_version").Positive().Optional().Nillable().Comment("变更后版本"),
		hcmText("outcome", "处理结果", 24),
		hcmOptionalText("reason_code", "原因类别", 64),
		hcmJSON("details", "受限摘要"),
	)
}

// Indexes 保证业务审计与状态历史唯一性并支持范围检索。
func (HcmEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "trace_id", "id").StorageKey("ix_hcm_event_1"),
		index.Fields("tenant_id", "book_id", "object_key", "created_at", "id").StorageKey("ix_hcm_event_2"),
		index.Fields("tenant_id", "actor_key", "created_at", "id").StorageKey("ix_hcm_event_3"),
		index.Fields("tenant_id", "event_code", "created_at", "id").StorageKey("ix_hcm_event_4"),
		index.Fields("tenant_id", "command_id").StorageKey("ix_hcm_event_5"),
	}
}
