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

// Store 门店表 Schema（STO 模块主数据，设计依据 docs/modules/sto-db-and-flow.md §2.2）
type Store struct {
	ent.Schema
}

// Annotations 表注解：业务域前缀 sto_（DD-01），与脚手架系统域 sys_ 区隔
func (Store) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sto_stores",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("门店表"),
	}
}

// Fields 字段定义（审计通用字段由 Mixin 提供：id/created_at/updated_at/deleted_at/created_by/updated_by/tenant_id/remark）
func (Store) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			Comment("门店名称，1～50字符，存活记录内唯一（STO-R16）").
			MaxLen(50).
			NotEmpty().
			Optional().
			Nillable(),

		field.String("code").
			Comment("门店编码；手填 ^[A-Za-z0-9-]{2,20}$，未填由系统生成 ST+6位序号；创建后不可修改（不可变性由服务层 updateMask 白名单保障，STO-R17）").
			MaxLen(20).
			Optional().
			Nillable(),

		field.Enum("status").
			Comment("门店状态：ENABLED=启用 / DISABLED=停用，新建默认启用（STO-R01）").
			NamedValues(
				"Enabled", "ENABLED",
				"Disabled", "DISABLED",
			).
			Default("ENABLED").
			Optional().
			Nillable(),

		field.String("province").
			Comment("省（行政区划名称，STO-R24）").
			MaxLen(50).
			Optional().
			Nillable(),

		field.String("city").
			Comment("市（行政区划名称）").
			MaxLen(50).
			Optional().
			Nillable(),

		field.String("district").
			Comment("区/县（行政区划名称）").
			MaxLen(50).
			Optional().
			Nillable(),

		field.String("address").
			Comment("详细地址，1～200字符（STO-R24）").
			MaxLen(200).
			Optional().
			Nillable(),

		field.Float("longitude").
			Comment("经度，[-180,180]，6位小数（STO-R26；定点数防精度漂移）").
			SchemaType(map[string]string{
				dialect.MySQL:    "decimal(10,6)",
				dialect.Postgres: "numeric(10,6)",
			}).
			Optional().
			Nillable(),

		field.Float("latitude").
			Comment("纬度，[-90,90]，6位小数（STO-R26）").
			SchemaType(map[string]string{
				dialect.MySQL:    "decimal(10,6)",
				dialect.Postgres: "numeric(10,6)",
			}).
			Optional().
			Nillable(),

		field.String("phone").
			Comment("联系电话：手机/固话/400/800热线，格式校验在服务层（STO-R27）").
			MaxLen(32).
			Optional().
			Nillable(),

		field.String("customer_service_qr_url").
			Comment("客服二维码图片MinIO地址（选填，STO-R28）").
			MaxLen(500).
			Optional().
			Nillable(),

		field.String("qr_verify_code").
			Comment("门店二维码当前验证码，8位[0-9a-z]，加密安全随机源生成（STO-R07）").
			MaxLen(8).
			Optional().
			Nillable(),

		field.String("qr_image_url").
			Comment("二维码成品图MinIO地址（STO-R21；上传失败时为空，查看接口懒补偿）").
			MaxLen(500).
			Optional().
			Nillable(),

		field.Time("qr_refreshed_at").
			Comment("验证码最近刷新时间（首次=创建时间）").
			Optional().
			Nillable(),

		field.Uint32("qr_refreshed_by").
			Comment("验证码最近刷新操作人用户ID").
			Optional().
			Nillable(),

		field.Uint32("version").
			Comment("乐观锁版本号，业务编辑每次+1（BR-06/STO-R18）").
			Default(1),

		field.Uint64("deleted_token").
			Comment("逻辑删除哨兵：存活=0，删除时写入行ID；配合唯一索引实现条件唯一（DD-03）").
			Default(0),
	}
}

// Mixin 通用字段组合：自增主键/时间三件套/操作人三件套（含deleted_by）/租户/备注（不用SwitchStatus——状态为业务自定义枚举DD-05；不用SortOrder——列表按更新时间排序）
func (Store) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.Remark{},
	}
}

// Indexes 索引定义（数据量≤1000，索引以承载唯一性约束为主，设计文档 §2.3）
func (Store) Indexes() []ent.Index {
	return []ent.Index{
		// 名称存活唯一：存活记录 deleted_token=0 同名冲突；已删记录 token=行ID 互不冲突 → 名称释放复用（STO-R16/R04）
		index.Fields("tenant_id", "name", "deleted_token").
			Unique().
			StorageKey("uix_sto_store_tenant_name_del"),

		// 编码存活唯一（自动编码事务中间态为 NULL，不参与唯一冲突；STO-R17）
		index.Fields("tenant_id", "code", "deleted_token").
			Unique().
			StorageKey("uix_sto_store_tenant_code_del"),

		// 下游"启用门店候选"高频过滤（ACT-05 选店/账号绑定，status=ENABLED）
		index.Fields("tenant_id", "status").
			StorageKey("idx_sto_store_tenant_status"),

		// 列表默认按更新时间倒序（STO-R12）
		index.Fields("updated_at").
			StorageKey("idx_sto_store_updated_at"),

		// 审计回溯，沿用脚手架惯例
		index.Fields("created_by", "created_at").
			StorageKey("idx_sto_store_created_by_created_at"),
	}
}
