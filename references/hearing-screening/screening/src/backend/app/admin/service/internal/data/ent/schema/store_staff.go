package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// StoreStaff 门店员工表 Schema（独立账号体系，对齐 ext-full-yqs property_staff 模式）。
// 门店端有自己的 username/password(bcrypt)，不依赖 sys_users 认证。
// store_id 直接 FK 到 sto_stores；user_id 懒关联 sys_users（VER 兼容）。
type StoreStaff struct {
	ent.Schema
}

// Annotations 表注解：STO 域 bare 前缀 sto_（对齐 sto_stores / sto_store_users）
func (StoreStaff) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sto_store_staff",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("门店员工表（独立账号体系，bcrypt 密码，对齐物业端 property_staff 模式）"),
	}
}

// Fields 字段定义
func (StoreStaff) Fields() []ent.Field {
	return []ent.Field{
		// 登录账号（唯一）
		field.String("username").
			Comment("登录账号").
			NotEmpty().
			Unique(),

		// 登录密码（bcrypt 加密存储）
		field.String("password").
			Comment("登录密码(bcrypt加密存储)").
			NotEmpty().
			Sensitive(),

		// 手机号
		field.String("phone").
			Comment("手机号").
			Optional().
			Nillable(),

		// 姓名
		field.String("name").
			Comment("姓名").
			NotEmpty(),

		// 所属门店ID（直接 FK → sto_stores）
		field.Uint32("store_id").
			Comment("所属门店ID（逻辑FK→sto_stores）"),

		// 员工状态：ACTIVE=在职 / INACTIVE=停用
		field.Enum("status").
			Comment("状态：ACTIVE=在职 / INACTIVE=停用").
			Values("ACTIVE", "INACTIVE").
			Default("ACTIVE"),

		// 关联系统用户 ID（懒创建：首次登录或管理端创建时自动建 sys_users，回填此字段）
		// VER 兼容：GetUserActiveStoreId 通过 sys_store_users 查，此处仅用于关联审计
		field.Uint32("user_id").
			Comment("关联系统用户ID（懒创建，首次登录或创建时回填）").
			Default(0).
			Optional().
			Nillable(),

		// 密码是否已修改（首次登录需改密标记）
		field.Bool("password_changed").
			Comment("密码是否已修改（false=首次登录需改密）").
			Default(false).
			Optional(),

		// 时间戳
		field.Time("created_at").
			Comment("创建时间").
			Default(time.Now).
			Optional().
			Nillable(),

		field.Time("updated_at").
			Comment("更新时间").
			Default(time.Now).
			UpdateDefault(time.Now).
			Optional().
			Nillable(),
	}
}

// Mixin 通用字段组合：自增主键 + 软删除
func (StoreStaff) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.SoftDelete{},
	}
}

// Indexes 索引定义
func (StoreStaff) Indexes() []ent.Index {
	return []ent.Index{
		// 按用户名查（唯一，登录 + 查重）
		index.Fields("username").
			Unique().
			StorageKey("uix_sto_store_staff_username"),

		// 按门店查员工列表
		index.Fields("store_id").
			StorageKey("idx_sto_store_staff_store_id"),

		// 按状态过滤
		index.Fields("status").
			StorageKey("idx_sto_store_staff_status"),

		// 按 user_id 反查（GetByUserID，ChangePassword 路径）
		index.Fields("user_id").
			StorageKey("idx_sto_store_staff_user_id"),
	}
}
