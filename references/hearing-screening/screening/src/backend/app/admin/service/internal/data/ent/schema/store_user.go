package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// StoreUser 店员-门店绑定表 Schema（STO 域，绑定驱动可见性 D-01；VER 首落地，设计 ver-db-and-flow.md §2.2）。
// 1:1「同一时刻仅一家门店」由 (tenant_id,user_id) WHERE status='ACTIVE' 偏唯一索引 DB 层强制（P1-13）
// + service 换绑条件更新；回绑历史门店走 INACTIVE→ACTIVE 复用行，避免撞 (tenant,user,store) 联合唯一。
// 不用 SwitchStatus（status 为业务自定义枚举，同 store.go/user_role.go）；不声明 ent edges。
type StoreUser struct {
	ent.Schema
}

// Annotations 表注解：STO 域 bare 前缀 sto_（对齐 sto_stores）
func (StoreUser) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sto_store_users",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("店员-门店绑定表（1:1 当前有效，绑定驱动可见性 D-01）"),
	}
}

// Fields 字段定义（审计通用字段由 Mixin 提供：id/created_at/updated_at/created_by/updated_by/tenant_id/remark）
func (StoreUser) Fields() []ent.Field {
	return []ent.Field{
		// 绑定用户（店员/医生 ROLE-B/C 账号，逻辑 FK→sys_users）
		field.Uint32("user_id").
			Comment("绑定用户ID（店员/医生 ROLE-B/C，逻辑FK→sys_users）"),

		// 绑定门店（逻辑 FK→sto_stores，启用状态）
		field.Uint32("store_id").
			Comment("绑定门店ID（逻辑FK→sto_stores，启用状态）"),

		// 绑定状态：ACTIVE=当前所属门店 / INACTIVE=已停用（换绑/解绑）
		// 1:1 当前有效：同一 user 同时仅一条 ACTIVE（service 换绑条件更新保证）
		field.Enum("status").
			Comment("绑定状态：ACTIVE=当前所属门店 / INACTIVE=已停用（换绑/解绑）").
			NamedValues(
				"Active", "ACTIVE",
				"Inactive", "INACTIVE",
			).
			Default("ACTIVE"),

		// 生效时间
		field.Time("start_at").
			Comment("生效时间").
			Optional().
			Nillable(),

		// 失效时间（换绑/解绑时写）
		field.Time("end_at").
			Comment("失效时间（换绑/解绑时写）").
			Optional().
			Nillable(),

		// 分配时间
		field.Time("assigned_at").
			Comment("分配时间").
			Optional().
			Nillable(),

		// 分配者用户ID（主办方）
		field.Uint32("assigned_by").
			Comment("分配者用户ID（主办方）").
			Optional().
			Nillable(),
	}
}

// Mixin 通用字段组合：自增主键/时间/操作人/租户/备注。
// 无 SwitchStatus（自定义枚举）；无 is_primary（1:1 冗余，status='ACTIVE' 即当前所属）；
// 无 deleted_token（停用走 status=INACTIVE 保留换店历史，append + deactivate）。
func (StoreUser) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.Remark{},
	}
}

// Indexes 索引定义
func (StoreUser) Indexes() []ent.Index {
	return []ent.Index{
		// (tenant_id, user_id, store_id) 联合唯一：防重复绑定记录（同一用户对同一门店不重复建记录）
		index.Fields("tenant_id", "user_id", "store_id").
			Unique().
			StorageKey("uix_sto_store_user_tenant_user_store"),

		// (tenant_id, user_id) 偏唯一（WHERE status='ACTIVE'，P1-13）：DB 层强制「同一 user 同时仅一条 ACTIVE」，
		// 兜底并发首绑/换绑产生多条 ACTIVE（此前仅靠 service 条件更新，无 DB 约束）。
		// ⚠️ 迁移前置：线上若已存在同 (tenant,user) 多条 ACTIVE，须先去重（保留最新，其余置 INACTIVE）再建此索引。
		index.Fields("tenant_id", "user_id").
			Unique().
			Annotations(entsql.IndexWhere("status = 'ACTIVE'")).
			StorageKey("uix_sto_store_user_active"),

		// 按 user 查当前 ACTIVE 绑定（VER/DAT/HOM 绑定驱动可见性核心查询 GetUserActiveStoreId）
		index.Fields("tenant_id", "user_id", "status").
			StorageKey("idx_sto_store_user_tenant_user_status"),

		// 按 store 反查门店下店员（门店用户管理 + VER 核销记录店员名展示）
		index.Fields("tenant_id", "store_id", "status").
			StorageKey("idx_sto_store_user_tenant_store_status"),
	}
}
