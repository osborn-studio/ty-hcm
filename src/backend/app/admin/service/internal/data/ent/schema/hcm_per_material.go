// 资料版本和原始密文通过独立用途关联。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// perTenantRefs 为企业内的逻辑关联和跨账套引用提供反查入口。
func perTenantRefs(prefix string, names ...string) []ent.Index {
	keys := []ent.Index{index.Fields("tenant_id", "id").Unique()}
	// 每项关联单独可按企业反查。
	for _, name := range names {
		keys = append(keys, index.Fields("tenant_id", name).StorageKey("ix_per_"+prefix+"_"+name))
	}
	return keys
}

// HcmPerProfile 保存个人资料版本。
type HcmPerProfile struct{ ent.Schema }

// Annotations 规定个人资料版本的物理表名。
func (HcmPerProfile) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_profile", "个人资料版本")
}

// Fields 定义个人资料版本的归属和业务字段。
func (HcmPerProfile) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("person_id").Positive().Comment("永久档案"), hcmText("field_code", "资料项", 24),
		field.Int64("edition").Positive().Comment("资料版号"), field.Int64("secret_id").Positive().Optional().Nillable().Comment("密文引用"),
		field.Int64("revision_id").Positive().Optional().Nillable().Comment("来源修订"), field.Int64("command_id").Positive().Comment("来源命令"),
		field.Time("active_from").Comment("生效时刻"), field.Time("active_until").Optional().Nillable().Comment("失效时刻"),
	)
}

// Indexes 约束个人资料版本的业务键并支持关联反查。
func (HcmPerProfile) Indexes() []ent.Index {
	keys := perTenantRefs("profile", "secret_id", "revision_id", "command_id")
	return append(keys,
		index.Fields("tenant_id", "person_id", "field_code", "edition").Unique().StorageKey("ux_per_profile_edition"),
	)
}

// HcmPerSecret 保存资料密封记录。
type HcmPerSecret struct{ ent.Schema }

// Annotations 规定资料密封记录的物理表名。
func (HcmPerSecret) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_secret", "资料密封记录")
}

// Fields 定义资料密封记录的归属和业务字段。
func (HcmPerSecret) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		hcmText("uid", "密文编号", 64), hcmText("item", "资料类别", 24),
		field.Int64("case_id").Positive().Optional().Nillable().Comment("来源原单"), field.Int64("batch_id").Positive().Optional().Nillable().Comment("来源批次"),
		field.Int64("command_id").Positive().Optional().Nillable().Comment("来源命令"), field.Int64("person_id").Positive().Optional().Nillable().Comment("来源人员"),
		field.Bytes("cipher").Sensitive().Optional().Nillable().Comment("带认证标签和随机数的密文"), hcmOptionalText("object_key", "密文对象键", 128),
		field.Int32("key_version").Comment("密钥版本"), hcmRegistrationDigest("digest", "内容摘要", false),
		// 保留资料密封记录对应的业务依据。
		hcmRegistrationDigest("marker", "证件核对标记", true), field.Time("purged_at").Optional().Nillable().Comment("清除时刻"),
		hcmDefault("erase_state", "清除状态", "OPEN"), field.Int32("erase_epoch").Default(0).Comment("清除代次"),
	)
}

// Indexes 约束资料密封记录的业务键并支持关联反查。
func (HcmPerSecret) Indexes() []ent.Index {
	keys := perTenantRefs("secret", "case_id", "batch_id", "command_id", "object_key")
	return append(keys,
		index.Fields("tenant_id", "uid").Unique().StorageKey("ux_per_secret_uid"),
		index.Fields("tenant_id", "person_id", "item").StorageKey("ix_per_secret_person"),
		// 写入前按企业和资料类别检查更高密钥版本。
		index.Fields("tenant_id", "item", "key_version").StorageKey("ix_per_secret_key_version"),
		index.Fields("tenant_id", "marker").StorageKey("ix_per_secret_marker"),
	)
}

// HcmPerRetention 保存资料使用事项。
type HcmPerRetention struct{ ent.Schema }

// Annotations 规定资料使用事项的物理表名。
func (HcmPerRetention) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_retention", "资料使用事项")
}

// Fields 定义资料使用事项的归属和业务字段。
func (HcmPerRetention) Fields() []ent.Field {
	cols := append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols,
		field.Int64("secret_id").Positive().Comment("原密文"), hcmOptionalText("company_key", "所属公司", 64),
		field.Int64("book_id").Positive().Comment("业务账套"), field.Int64("case_id").Positive().Optional().Nillable().Comment("关联原单"),
		field.Int64("employment_id").Positive().Optional().Nillable().Comment("关联工作"), hcmOptionalText("subject_key", "登记或已核人员", 64),
		field.Int64("profile_id").Positive().Optional().Nillable().Comment("资料版本"), hcmText("scope_key", "用途键", 64),
		field.Time("from_at").Comment("用途开始时刻"), field.Time("use_until").Optional().Nillable().Comment("截止时刻"),
		// 保留资料使用事项对应的业务依据。
		field.Time("due_at").Optional().Nillable().Comment("到期时刻"), hcmText("state", "使用状态", 24),
		field.Time("closed_at").Optional().Nillable().Comment("封闭时刻"),
	)
}

// Indexes 约束资料使用事项的业务键并支持关联反查。
func (HcmPerRetention) Indexes() []ent.Index {
	keys := perTenantRefs("retention", "company_key", "book_id", "case_id", "profile_id", "scope_key")
	return append(keys,
		index.Fields("tenant_id", "secret_id", "scope_key", "from_at").Unique().StorageKey("ux_per_retention_scope"),
		index.Fields("tenant_id", "state", "due_at", "id").StorageKey("ix_per_retention_due"),
		index.Fields("tenant_id", "employment_id", "state").StorageKey("ix_per_retention_job"),
		index.Fields("tenant_id", "subject_key", "state", "due_at", "id").StorageKey("ix_per_retention_subject"),
	)
}
