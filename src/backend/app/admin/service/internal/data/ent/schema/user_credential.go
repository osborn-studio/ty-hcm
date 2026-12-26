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

// UserCredential holds the schema definition for the UserCredential entity.
type UserCredential struct {
	ent.Schema
}

// Annotations 沿用平台凭据表及原注释设置。
func (UserCredential) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_user_credentials",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("用户认证信息表"),
	}
}

// Fields 按旧物理列序拼接，兼容升级和首次建库。
func (UserCredential) Fields() []ent.Field {
	cols := credentialIdentity()
	cols = append(cols, credentialMethods()...)
	cols = append(cols, credentialStatus()...)
	cols = append(cols, credentialSources()...)
	cols = append(cols, credentialExpiry()...)
	cols = append(cols, credentialIssue()...)
	return cols
}

// credentialIdentity 保留旧用户、身份类别与标识列。
func credentialIdentity() []ent.Field {
	return []ent.Field{
		field.Uint32("user_id").Comment("关联主表的用户ID").Nillable().Optional(),
		field.Enum("identity_type").Comment("认证方式类型").NamedValues(
			"Username", "USERNAME", "UserId", "USERID",
			"Email", "EMAIL", "Phone", "PHONE",
			"SocialOauth", "SOCIAL_OAUTH", "EnterpriseSso", "ENTERPRISE_SSO",
			"IdentityApiKey", "IDENTITY_API_KEY", "DeviceId", "DEVICE_ID",
			"Custom", "CUSTOM",
		).Default("USERNAME").Nillable().Optional(),
		field.String("identifier").Comment("身份唯一标识符").NotEmpty().Nillable().Optional(),
	}
}

// credentialMethods 原凭据枚举和默认值保持不变。
func credentialMethods() []ent.Field {
	return []ent.Field{
		field.Enum("credential_type").Comment("凭证类型").NamedValues(
			"PasswordHash", "PASSWORD_HASH", "ApiKey", "API_KEY",
			"ApiSecret", "API_SECRET", "AccessToken", "ACCESS_TOKEN",
			"RefreshToken", "REFRESH_TOKEN", "JWT", "JWT",
			"OauthToken", "OAUTH_TOKEN", "OauthAuthorizationCode", "OAUTH_AUTHORIZATION_CODE",
			"OauthClientCredentials", "OAUTH_CLIENT_CREDENTIALS",
			// 短时凭据、硬件和外部身份。
			"OTP", "OTP", "TOTP", "TOTP", "SmsOtp", "SMS_OTP",
			"EmailOtp", "EMAIL_OTP", "HardwareToken", "HARDWARE_TOKEN",
			"SoftwareToken", "SOFTWARE_TOKEN", "SecurityQuestion", "SECURITY_QUESTION",
			"Biometric", "BIOMETRIC", "BiometricToken", "BIOMETRIC_TOKEN",
			"SsoToken", "SSO_TOKEN", "SamlAssertion", "SAML_ASSERTION",
			"OpenidConnectIdToken", "OPENID_CONNECT_ID_TOKEN", "SessionCookie", "SESSION_COOKIE",
			"TemporaryCredential", "TEMPORARY_CREDENTIAL", "Custom", "CUSTOM",
			"ReservedForFuture", "RESERVED_FOR_FUTURE",
		).Default("PASSWORD_HASH").Nillable().Optional(),
	}
}

// credentialStatus 凭据内容、主凭据标记及校验状态。
func credentialStatus() []ent.Field {
	return []ent.Field{
		field.String("credential").Comment("凭证").NotEmpty().Nillable().Optional(),
		field.Bool("is_primary").Comment("是否主认证方式").Default(false).Nillable().Optional(),
		field.Enum("status").Comment("凭证状态").NamedValues(
			"Disabled", "DISABLED", "Enabled", "ENABLED",
			"Expired", "EXPIRED", "Unverified", "UNVERIFIED",
			"Removed", "REMOVED", "Blocked", "BLOCKED",
			"Temporary", "TEMPORARY",
		).Default("ENABLED").Nillable().Optional(),
	}
}

// credentialSources 扩展属性及第三方关联字段。
func credentialSources() []ent.Field {
	return []ent.Field{
		field.String("extra_info").Comment("扩展信息").SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).Nillable().Optional(),
		field.String("provider").Comment("第三方平台标识").Nillable().Optional(),
		field.String("provider_account_id").Comment("第三方平台的账号唯一ID").Nillable().Optional(),
	}
}

// credentialExpiry 激活和重置记录均保持旧列序。
func credentialExpiry() []ent.Field {
	return []ent.Field{
		field.String("activate_token_hash").Comment("激活令牌哈希（不要存明文）").MaxLen(255).Nillable().Optional(),
		field.Time("activate_token_expires_at").Comment("激活令牌到期时间").Nillable().Optional(),
		field.Time("activate_token_used_at").Comment("激活令牌使用时间，单次使用时记录").Nillable().Optional(),
		field.String("reset_token_hash").Comment("重置密码令牌哈希（不要存明文）").MaxLen(255).Nillable().Optional(),
		field.Time("reset_token_expires_at").Comment("重置令牌到期时间").Nillable().Optional(),
		field.Time("reset_token_used_at").Comment("重置令牌使用时间").Nillable().Optional(),
	}
}

// credentialIssue 仅在末尾追加可空发行序号与账号代次。
func credentialIssue() []ent.Field {
	return []ent.Field{
		field.Int64("issue_no").Positive().Optional().Nillable().Comment("凭据发行序号"),
		field.Int64("issue_epoch").Positive().Optional().Nillable().Comment("凭据发行时的账号代次"),
	}
}

// Mixin of the UserCredential.
func (UserCredential) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.TimeAt{},
		mixin.AutoIncrementId{},
		mixin.TenantID[uint32]{},
	}
}

// Indexes 按租户查找身份、用户、外部账号及有效期。
func (UserCredential) Indexes() []ent.Index {
	return []ent.Index{
		// 可空标识沿用原有唯一性策略。
		index.Fields("tenant_id", "user_id", "identity_type", "identifier").Unique().StorageKey("idx_sys_user_cred_tenant_uid_identity_identifier"),
		index.Fields("tenant_id", "identifier").StorageKey("idx_sys_user_cred_tenant_identifier"),
		index.Fields("tenant_id", "user_id").StorageKey("idx_sys_user_cred_tenant_user_id"),
		index.Fields("tenant_id", "provider", "provider_account_id").Unique().StorageKey("idx_sys_user_cred_tenant_provider_account"),
		// 提供商、主凭据标记、状态与过期时间均由租户限定。
		index.Fields("tenant_id", "provider").StorageKey("idx_sys_user_cred_tenant_provider"),
		index.Fields("tenant_id", "is_primary").StorageKey("idx_sys_user_cred_tenant_is_primary"),
		index.Fields("tenant_id", "status", "created_at").StorageKey("idx_sys_user_cred_tenant_status_created_at"),
		index.Fields("tenant_id", "activate_token_expires_at").StorageKey("idx_sys_user_cred_tenant_activate_expires_at"),
	}
}
