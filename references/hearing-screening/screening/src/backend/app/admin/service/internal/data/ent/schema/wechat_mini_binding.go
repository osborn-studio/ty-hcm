package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// WechatMiniBinding 微信小程序 OpenID 绑定表
type WechatMiniBinding struct {
	ent.Schema
}

func (WechatMiniBinding) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "wechat_mini_binding",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("微信小程序 OpenID 绑定表"),
	}
}

func (WechatMiniBinding) Fields() []ent.Field {
	return []ent.Field{
		field.Uint32("user_id").
			Comment("绑定用户ID"),
		field.String("env").
			Default("release").
			Comment("支付环境 (release / test)"),
		field.String("sub_app_id").
			Comment("微信小程序 AppID"),
		field.String("sub_open_id").
			Comment("微信小程序 OpenID"),
		field.String("session_key_cipher").
			Optional().
			Nillable().
			Comment("加密后的 session_key，可选"),
		field.Time("last_login_at").
			Optional().
			Nillable().
			Comment("最后登录时间"),
	}
}

func (WechatMiniBinding) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
	}
}

func (WechatMiniBinding) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("env", "sub_app_id", "user_id").
			Unique().
			StorageKey("idx_wechat_mini_binding_env_app_user"),
		index.Fields("env", "sub_app_id", "sub_open_id").
			StorageKey("idx_wechat_mini_binding_openid"),
	}
}
