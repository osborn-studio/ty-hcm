// 资料上传和临时块的占用记录。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerUpload 保存资料上传尝试。
type HcmPerUpload struct{ ent.Schema }

// Annotations 规定资料上传尝试的物理表名。
func (HcmPerUpload) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_upload", "资料上传尝试")
}

// Fields 定义资料上传尝试的归属和业务字段。
func (HcmPerUpload) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, perActorFields()...)
	return append(cols,
		field.Int64("root_id").Positive().Comment("首传编号"), field.Int32("attempt").Comment("尝试序号"),
		hcmText("target_key", "资料或导入意图", 128), field.Time("first_at").Comment("首次上传时刻"),
		field.Time("deadline").Comment("合成截止时刻"), hcmRegistrationDigest("expected_digest", "预期摘要", false),
		field.Int64("batch_id").Positive().Optional().Nillable().Comment("归属批次"), field.Int64("asset_id").Positive().Optional().Nillable().Comment("形成原件"),
		hcmText("state", "处理状态", 24),
	)
}

// Indexes 约束资料上传尝试的业务键并支持关联反查。
func (HcmPerUpload) Indexes() []ent.Index {
	keys := perBookRefs("upload", "member_id", "binding_id", "actor_key", "principal_key", "command_id", "batch_id", "asset_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "root_id", "attempt").Unique().StorageKey("ux_per_upload_attempt"),
		index.Fields("tenant_id", "book_id", "state", "deadline").StorageKey("ix_per_upload_deadline"),
		index.Fields("tenant_id", "book_id", "target_key", "first_at").StorageKey("ix_per_upload_target"),
	)
}

// HcmPerPart 保存上传临时块。
type HcmPerPart struct{ ent.Schema }

// Annotations 规定上传临时块的物理表名。
func (HcmPerPart) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_part", "上传临时块")
}

// Fields 定义上传临时块的归属和业务字段。
func (HcmPerPart) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("upload_id").Positive().Comment("上传尝试"), field.Int32("ordinal").Comment("块序号"),
		hcmText("object_key", "密文对象键", 128), hcmRegistrationDigest("digest", "内容摘要", false),
		field.Int64("size_bytes").Positive().Comment("字节数"), hcmText("state", "临时块状态", 24),
	)
}

// Indexes 约束上传临时块的业务键并支持关联反查。
func (HcmPerPart) Indexes() []ent.Index {
	keys := perBookRefs("part")
	return append(keys,
		index.Fields("tenant_id", "book_id", "upload_id", "ordinal").Unique().StorageKey("ux_per_part_ordinal"),
		index.Fields("tenant_id", "object_key").Unique().StorageKey("ux_per_part_object"),
	)
}
