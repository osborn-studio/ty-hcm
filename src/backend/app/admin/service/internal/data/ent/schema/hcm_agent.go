// AI 工具使用的个人令牌，只存摘要。本表由保护阶段的固定脚本建立，两边的列和索引须一致。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmAgentToken 一台已登录电脑的只读令牌。
type HcmAgentToken struct{ ent.Schema }

// Annotations 指定个人令牌的物理表。
func (HcmAgentToken) Annotations() []schema.Annotation {
	return hcmTable("hcm_agent_token", "AI 工具的个人令牌")
}

// Fields 签发时的内容都不可改，只有使用时间和撤销信息以后才写。
func (HcmAgentToken) Fields() []ent.Field {
	return append(hcmIdentity(),
		field.Int64("tenant_id").Range(1, 4294967295).Immutable().Comment("企业标识"),
		field.Int64("user_id").Range(1, 4294967295).Immutable().Comment("所属账号"),
		field.Int64("membership_id").Range(1, 4294967295).Immutable().Comment("签发时的企业成员"),
		field.Int64("binding_id").Positive().Optional().Nillable().Immutable().Comment("签发时对应的员工，没有关联时为空"),
		// 下面两项任一改变，令牌都不再有效，也不会自动恢复。
		field.Int64("account_epoch").Positive().Immutable().Comment("签发时的账号代次"),
		hcmFrozenDigest("credential_mark", "签发时的口令凭据标记"),
		field.Int64("book_id").Positive().Optional().Nillable().Immutable().Comment("选定的账套"),
		hcmFrozenDigest("token_digest", "令牌摘要"),
		// 名字和来源由对方自报，只供本人辨认。
		field.String("device_name").NotEmpty().MaxRuneLen(64).SchemaType(hcmVarchar(64)).Immutable().Comment("电脑名字"),
		field.String("channel").NotEmpty().MaxRuneLen(8).SchemaType(hcmVarchar(8)).Immutable().Comment("自报来源"),
		field.Strings("scopes").Immutable().Comment("能读的项目"),
		field.Time("expires_at").Immutable().Comment("到期时刻"),
		field.Time("last_used_at").Optional().Nillable().Comment("最近使用时刻，最多每十分钟写一次"),
		// 撤销后不删除，供本人和管理员核对。
		field.Time("revoked_at").Optional().Nillable().Comment("撤销时刻"),
		hcmOptionalPlatform("revoked_by", "撤销人账号"),
		hcmOptionalText("revoke_reason", "撤销原因", 500),
	)
}

// Indexes 按摘要找令牌，按账号列清单。
func (HcmAgentToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token_digest").Unique().StorageKey("ux_hcm_agent_token_digest"),
		index.Fields("tenant_id", "user_id", "id").StorageKey("ix_hcm_agent_token_owner"),
	}
}

// hcmFrozenDigest 签发后不可改的固定长度摘要。
func hcmFrozenDigest(name, comment string) ent.Field {
	return field.String(name).MinLen(64).MaxLen(64).SchemaType(hcmDigestType()).Immutable().Comment(comment)
}
