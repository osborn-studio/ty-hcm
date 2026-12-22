// 核算组织只引用 Holo 稳定编号，账套和组织共同限定客户边界。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmBookOrg 保存账套核算范围与独立核准记录。
type HcmBookOrg struct{ ent.Schema }

// Annotations 指定核算组织映射表。
func (HcmBookOrg) Annotations() []schema.Annotation {
	return hcmTable("hcm_book_org", "企业账套与组织映射")
}

// Fields 核算范围有效期独立于管理员授权期。
func (HcmBookOrg) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	return append(cols,
		hcmPlatform("org_id", "Holo 组织稳定标识"),
		hcmText("purpose", "主核算或汇总用途", 16),
		hcmText("business", "核算业务", 64),
		field.Bool("include_children").Default(false).Comment("包含有效下级"),
		field.Time("valid_from").Comment("映射生效时刻"),
		field.Time("valid_until").Optional().Nillable().Comment("映射截止时刻，不含"),
		hcmText("evidence", "批准来源和版本", 500),
		hcmOptionalText("approval_id", "受控开账核准编号", 128),
		hcmOptionalText("request_key", "开账请求编号", 128),
		hcmOptionalText("digest", "开账内容摘要", 64),
	)
}

// Indexes 每份批准只能用于一次增开，同一请求只能取得原回执。
func (HcmBookOrg) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "approval_id").Unique(),
		index.Fields("tenant_id", "request_key").Unique(),
		index.Fields("tenant_id", "business", "org_id", "valid_from"),
	)
}
