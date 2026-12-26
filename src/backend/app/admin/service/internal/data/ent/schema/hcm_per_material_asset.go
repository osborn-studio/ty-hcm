// 原件登记、识别和查阅按不同授权时点留存。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerAsset 保存密封原件。
type HcmPerAsset struct{ ent.Schema }

// Annotations 规定密封原件的物理表名。
func (HcmPerAsset) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_asset", "密封原件")
}

// Fields 定义密封原件的归属和业务字段。
func (HcmPerAsset) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("secret_id").Positive().Comment("密文编号"), field.Int64("file_ref_id").Positive().Optional().Nillable().Comment("业务附件"),
		field.Int64("artifact_id").Positive().Optional().Nillable().Comment("批次文件"), hcmText("category", "原件类别", 24),
		field.Int32("seq").Comment("槽位序号"), field.Int64("edition").Positive().Comment("版本"),
		hcmJSON("field_set", "字段范围"), field.Int64("size_bytes").Positive().Comment("字节数"),
		field.Time("first_at").Comment("首次上传时刻"), field.Time("superseded_at").Optional().Nillable().Comment("被替代时刻"),
	)
}

// Indexes 约束密封原件的业务键并支持关联反查。
func (HcmPerAsset) Indexes() []ent.Index {
	keys := perTenantRefs("asset", "artifact_id")
	return append(keys,
		index.Fields("tenant_id", "secret_id").Unique().StorageKey("ux_per_asset_secret"),
		hcmUniqueWhere("ux_per_asset_file", "file_ref_id IS NOT NULL", "tenant_id", "file_ref_id"),
	)
}

// HcmPerRecognition 保存原件识别任务。
type HcmPerRecognition struct{ ent.Schema }

// Annotations 规定原件识别任务的物理表名。
func (HcmPerRecognition) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_recognition", "原件识别任务")
}

// Fields 定义原件识别任务的归属和业务字段。
func (HcmPerRecognition) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("asset_id").Positive().Comment("原件编号"), hcmText("field_code", "资料项", 24),
		hcmText("engine_version", "识别引擎版本", 64), hcmRegistrationDigest("basis_digest", "依据摘要", false),
		field.Int64("result_secret_id").Positive().Optional().Nillable().Comment("结果密文"), hcmText("state", "任务状态", 24),
		hcmOptionalText("verdict", "核对结论", 24), field.Time("lease_until").Optional().Nillable().Comment("租约截止时刻"),
	)
}

// Indexes 约束原件识别任务的业务键并支持关联反查。
func (HcmPerRecognition) Indexes() []ent.Index {
	keys := perTenantRefs("recognition", "result_secret_id")
	return append(keys,
		index.Fields("tenant_id", "asset_id", "field_code", "engine_version", "basis_digest").Unique().StorageKey("ux_per_recognition_input"),
		index.Fields("tenant_id", "state", "lease_until", "id").StorageKey("ix_per_recognition_queue"),
	)
}

// HcmPerViewLog 保存逐件查阅凭据。
type HcmPerViewLog struct{ ent.Schema }

// Annotations 规定逐件查阅凭据的物理表名。
func (HcmPerViewLog) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_view_log", "逐件查阅凭据")
}

// Fields 定义逐件查阅凭据的归属和业务字段。
func (HcmPerViewLog) Fields() []ent.Field {
	cols := hcmBookFields()
	return append(cols,
		hcmPlatform("user_id", "查阅账号"), field.Int64("binding_id").Positive().Comment("查阅绑定"),
		hcmText("purpose", "用途", 24), field.Int64("case_id").Positive().Optional().Nillable().Comment("原单"),
		field.Int64("person_id").Positive().Optional().Nillable().Comment("人员"), hcmText("field_code", "资料项", 24),
		field.Int64("secret_id").Positive().Comment("密文编号"), hcmText("trace_key", "追踪标识", 128),
		hcmRegistrationDigest("scope_digest", "授权摘要", false), field.Int64("revision_id").Positive().Optional().Nillable().Comment("原单修订"),
		// 保留逐件查阅凭据对应的业务依据。
		field.Int64("task_id").Positive().Optional().Nillable().Comment("审批任务"), field.Int32("generation").Optional().Nillable().Comment("处理代次"),
		field.Int64("pool_id").Positive().Optional().Nillable().Comment("待办池"), field.Int64("review_id").Positive().Optional().Nillable().Comment("核对事项"),
		field.Int64("owner_epoch").Positive().Optional().Nillable().Comment("经办代次"), hcmRegistrationDigest("set_digest", "候选组摘要", true),
		field.Int64("asset_id").Positive().Optional().Nillable().Comment("原件"), hcmText("read_key", "查阅键", 64),
		hcmText("phase", "受控查阅阶段", 24),
	)
}

// Indexes 约束逐件查阅凭据的业务键并支持关联反查。
func (HcmPerViewLog) Indexes() []ent.Index {
	keys := perBookRefs("view_log", "binding_id", "case_id", "person_id", "trace_key", "revision_id", "task_id", "pool_id", "review_id", "asset_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "user_id", "created_at").StorageKey("ix_per_view_log_user"),
		index.Fields("tenant_id", "book_id", "secret_id", "created_at").StorageKey("ix_per_view_log_secret"),
		index.Fields("tenant_id", "book_id", "read_key", "phase").Unique().StorageKey("ux_per_view_log_phase"),
	)
}
