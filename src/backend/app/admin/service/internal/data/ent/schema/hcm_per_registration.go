// 入职登记、本人入口和凭据发行镜像，保留无正式人员时的兼容关联。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerRegistration 入职登记及其主体关联状态。
type HcmPerRegistration struct{ ent.Schema }

// Annotations 指定入职登记的物理表。
func (HcmPerRegistration) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_registration", "入职登记")
}

// Fields 定义企业级登记、版本及业务列。
func (HcmPerRegistration) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	cols = append(cols, hcmVersioned()...)
	return append(cols, hcmPerRegistrationColumns()...)
}

// hcmPerRegistrationColumns 逐列保留登记号、签发依据及可空关联。
func hcmPerRegistrationColumns() []ent.Field {
	return []ent.Field{
		hcmText("reg_key", "企业内登记号", 64),
		hcmOptionalText("company_key", "公司标识", 64),
		hcmText("subject_key", "登记或已核人员稳定关联键", 64),
		field.Int64("issue_book_id").Positive().Comment("签发账套标识"),
		hcmPlatform("issuer_member", "签发成员标识"),
		field.Int64("template_id").Positive().Optional().Nillable().Comment("模板政策标识"),
		hcmRegistrationDigest("scope_digest", "授权范围摘要", false),
		// 预发阶段可以没有核实记录或关联原单。
		hcmOptionalText("verified_ref", "核实记录引用", 128),
		hcmRegistrationDigest("body_digest", "登记正文摘要", true),
		field.Int64("case_id").Positive().Optional().Nillable().Comment("关联原单标识"),
		field.Int64("alias_id").Positive().Optional().Nillable().Comment("原登记标识"),
		hcmText("state", "登记状态", 24),
	}
}

// Indexes 保证登记号及原单唯一，并支持按主体和状态反查。
func (HcmPerRegistration) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique().StorageKey("ux_per_registration_id"),
		index.Fields("tenant_id", "reg_key").Unique().StorageKey("ux_per_registration_key"),
		hcmUniqueWhere("ux_per_registration_case", "case_id IS NOT NULL", "tenant_id", "case_id"),
		index.Fields("tenant_id", "subject_key", "state").StorageKey("ix_per_registration_subject"),
		// 关联对象反查同时覆盖当前与历史记录。
		index.Fields("tenant_id", "company_key").StorageKey("ix_per_registration_company_key"),
		index.Fields("tenant_id", "issue_book_id").StorageKey("ix_per_registration_issue_book_id"),
		index.Fields("tenant_id", "issuer_member").StorageKey("ix_per_registration_issuer_member"),
		index.Fields("tenant_id", "template_id").StorageKey("ix_per_registration_template_id"),
		index.Fields("tenant_id", "alias_id").StorageKey("ix_per_registration_alias_id"),
		// 核实记录独立于原单和模板归档。
		index.Fields("tenant_id", "verified_ref").StorageKey("ix_per_registration_verified_ref"),
	}
}

// hcmRegistrationDigest 使用设计订正后的 varchar(64) 保存固定长度摘要。
func hcmRegistrationDigest(name, comment string, optional bool) ent.Field {
	f := field.String(name).MinLen(64).MaxRuneLen(64).SchemaType(hcmVarchar(64)).Comment(comment)
	// 可空摘要表示尚未形成正文，不能以空字符串替代。
	if optional {
		f.Optional().Nillable()
	}
	return f
}

// HcmPerEntryAccess 原单绑定的本人办理入口及账号代次。
type HcmPerEntryAccess struct{ ent.Schema }

// Annotations 指定本人入口的物理表。
func (HcmPerEntryAccess) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_entry_access", "本人办理入口")
}

// Fields 定义企业账套级入口、版本及代次列。
func (HcmPerEntryAccess) Fields() []ent.Field {
	cols := hcmBookFields()
	cols = append(cols, hcmVersioned()...)
	return append(cols, hcmPerEntryAccessColumns()...)
}

// hcmPerEntryAccessColumns 允许绑定为空，但原单、登记、账号和成员必须明确。
func hcmPerEntryAccessColumns() []ent.Field {
	return []ent.Field{
		field.Int64("case_id").Positive().Comment("所属原单标识"),
		field.Int64("registration_id").Positive().Comment("所属登记标识"),
		hcmPlatform("user_id", "本人账号标识"),
		hcmPlatform("member_id", "本人成员标识"),
		field.Int64("binding_id").Positive().Optional().Nillable().Comment("已核人员绑定标识"),
		field.Int64("epoch").Positive().Comment("账号代次"),
		field.Bool("dedicated").Default(false).Comment("是否本人专用入口"),
		hcmText("state", "入口状态", 24),
		field.Time("expires_at").Optional().Nillable().Comment("入口到期时刻"),
	}
}

// Indexes 保留账套公共索引、代次唯一、每单未失效唯一和账号反查。
func (HcmPerEntryAccess) Indexes() []ent.Index {
	return append(perBookRefs("entry_access", "registration_id", "member_id", "binding_id"),
		index.Fields("tenant_id", "book_id", "case_id", "user_id", "epoch").Unique().StorageKey("ux_per_entry_access_epoch"),
		hcmUniqueWhere("ux_per_entry_access_live", "state <> 'INVALID'", "tenant_id", "book_id", "case_id"),
		index.Fields("tenant_id", "book_id", "user_id", "state", "expires_at").StorageKey("ix_per_entry_access_user"),
	)
}

// HcmPerActivation 平台凭据发行、撤销、过期和已用事件的只追加镜像。
type HcmPerActivation struct{ ent.Schema }

// Annotations 指定凭据发行历史的物理表。
func (HcmPerActivation) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_activation", "凭据发行历史")
}

// Fields 定义企业级发行事件，不保存凭据或激活令牌验真值。
func (HcmPerActivation) Fields() []ent.Field {
	cols := hcmIdentity()
	cols = append(cols, hcmPlatform("tenant_id", "企业标识"))
	return append(cols, hcmPerActivationColumns()...)
}

// hcmPerActivationColumns 逐列记录发行对象、序号、代次、命令和到期时刻。
func hcmPerActivationColumns() []ent.Field {
	return []ent.Field{
		hcmPlatform("user_id", "凭据所属账号标识"),
		hcmPlatform("credential_id", "平台凭据标识"),
		field.Int64("epoch").Positive().Comment("发行时的账号代次"),
		field.Int64("issue_no").Positive().Comment("凭据发行序号"),
		hcmText("kind", "发行事件类型", 24),
		field.Int64("command_id").Positive().Comment("发行命令标识"),
		hcmPlatform("operator_id", "发行操作账号标识"),
		field.Time("expires_at").Comment("本次发行到期时刻"),
	}
}

// Indexes 保证同类发行事件唯一，并支持按账号和代次回查。
func (HcmPerActivation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique().StorageKey("ux_per_activation_id"),
		index.Fields("tenant_id", "credential_id", "issue_no", "kind").Unique().StorageKey("ux_per_activation_issue"),
		index.Fields("tenant_id", "user_id", "epoch").StorageKey("ix_per_activation_user"),
		// 关联对象反查同时覆盖当前与历史记录。
		index.Fields("tenant_id", "operator_id").StorageKey("ix_per_activation_operator_id"),
		index.Fields("tenant_id", "command_id").StorageKey("ix_per_activation_command_id"),
	}
}
