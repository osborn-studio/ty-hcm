// 导入及旧档按行、按人留存转换依据。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerImportLine 保存分人导入行。
type HcmPerImportLine struct{ ent.Schema }

// Annotations 规定分人导入行的物理表名。
func (HcmPerImportLine) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_import_line", "分人导入行")
}

// Fields 定义分人导入行的归属和业务字段。
func (HcmPerImportLine) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmText("attempt_key", "本次尝试", 64), field.Int64("prior_id").Positive().Optional().Nillable().Comment("原始记录"),
		hcmText("subject_key", "人员稳定键", 64), hcmText("company_key", "公司标识", 64),
		hcmOptionalText("staff_no", "员工编号", 64), field.Int64("registration_id").Positive().Optional().Nillable().Comment("登记号"),
		field.Int64("batch_id").Positive().Comment("原批次"), field.Int64("group_id").Positive().Comment("原分组"),
		field.Int64("item_id").Positive().Comment("原物理行"), field.Int32("row_no").Comment("行序"),
		// 保留分人导入行对应的业务依据。
		field.Int64("book_id").Positive().Comment("业务账套"), field.Int64("source_book_id").Positive().Comment("来源账套"),
		field.Int64("command_id").Positive().Optional().Nillable().Comment("办理命令"), field.Int64("case_id").Positive().Optional().Nillable().Comment("原单"),
		field.Int64("revision_id").Positive().Optional().Nillable().Comment("单据修订"), field.Int64("review_id").Positive().Optional().Nillable().Comment("核查事项"),
		hcmText("state", "核实状态", 24),
	)
}

// Indexes 约束分人导入行的业务键并支持关联反查。
func (HcmPerImportLine) Indexes() []ent.Index {
	keys := perTenantRefs("import_line", "prior_id", "company_key", "staff_no", "registration_id", "batch_id", "group_id", "book_id", "source_book_id", "command_id", "case_id", "revision_id", "review_id")
	return append(keys,
		index.Fields("tenant_id", "item_id").Unique().StorageKey("ux_per_import_line_item"),
		index.Fields("tenant_id", "attempt_key", "book_id", "row_no").Unique().StorageKey("ux_per_import_line_attempt"),
		index.Fields("tenant_id", "subject_key", "company_key").StorageKey("ix_per_import_line_subject"),
	)
}

// HcmPerArchiveMap 保存旧资料迁出凭据。
type HcmPerArchiveMap struct{ ent.Schema }

// Annotations 规定旧资料迁出凭据的物理表名。
func (HcmPerArchiveMap) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_archive_map", "旧资料迁出凭据")
}

// Fields 定义旧资料迁出凭据的归属和业务字段。
func (HcmPerArchiveMap) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	return append(cols,
		hcmText("object_kind", "原对象类别", 24), field.Int64("row_id").Positive().Comment("原记录编号"),
		hcmText("field_code", "原字段", 64), field.Int64("edition").Positive().Comment("原版本"),
		hcmRegistrationDigest("original_digest", "原始摘要", false), hcmText("proof_ref", "拆分或迁出凭据", 128),
		field.Int64("secret_id").Positive().Optional().Nillable().Comment("受控密文"), hcmText("state", "迁出状态", 24),
		field.Int64("command_id").Positive().Comment("迁出命令"),
	)
}

// Indexes 约束旧资料迁出凭据的业务键并支持关联反查。
func (HcmPerArchiveMap) Indexes() []ent.Index {
	keys := perTenantRefs("archive_map", "row_id", "proof_ref", "secret_id", "command_id")
	return append(keys,
		index.Fields("tenant_id", "object_kind", "row_id", "field_code", "edition").Unique().StorageKey("ux_per_archive_map_source"),
	)
}
