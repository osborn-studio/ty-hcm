// 编制额度、待遇时间线和期间闭锁按版本留存，引用、区间排他和库内检查由统一迁移试装。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerCapacity 保存门店稳定岗位在各期间的核准编制额度。
type HcmPerCapacity struct{ ent.Schema }

// Annotations 规定编制额度的物理表名。
func (HcmPerCapacity) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_capacity", "编制额度版本")
}

// Fields 额度按企业、公司和门店岗位生效，被替代的版本保留原值。
func (HcmPerCapacity) Fields() []ent.Field {
	cols := append(perTenantFields(), hcmVersioned()...)
	cols = append(cols, perDays()...)
	return append(cols,
		hcmText("company_key", "所属公司", 64), hcmPlatform("org_id", "所属门店"),
		hcmText("position_key", "稳定岗位", 64), hcmText("quota_key", "稳定额度键", 64),
		// 核定数量在应用层拒绝负数，库内非负检查由统一迁移试装。
		field.Int32("limit_count").Min(0).Comment("核定数量"),
		field.Int64("policy_id").Positive().Comment("核准政策"),
		field.Int64("superseded_by").Positive().Optional().Nillable().Comment("替代本版的新政策"),
	)
}

// Indexes 关联列按企业反查，同一额度键按生效日扫描。
func (HcmPerCapacity) Indexes() []ent.Index {
	keys := perTenantRefs("capacity", "company_key", "org_id", "position_key", "policy_id", "superseded_by")
	return append(keys, index.Fields("tenant_id", "quota_key", "valid_from").StorageKey("ix_per_capacity_quota"))
}

// HcmPerPay 保存雇佣在各期间的待遇依据，只引用密封金额。
type HcmPerPay struct{ ent.Schema }

// Annotations 规定待遇时间线的物理表名。
func (HcmPerPay) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_pay", "待遇时间线")
}

// Fields 待遇版本引用原单修订、所属雇佣和密封金额，工资原文不进入本表。
func (HcmPerPay) Fields() []ent.Field {
	return append(perEffective(),
		field.Int64("employment_id").Positive().Comment("所属雇佣"),
		hcmText("pay_group", "工资组", 64),
		hcmText("currency", "币种", 3),
		hcmText("unit_key", "工资待遇单位", 64),
		// 金额只保存密封记录引用，禁止存放工资原文。
		field.Int64("amount_id").Positive().Comment("金额密封记录"),
		field.Int64("policy_id").Positive().Comment("核准政策"),
		perReplaced(),
	)
}

// Indexes 所属雇佣、原单修订、密封金额等关联列按企业反查。
func (HcmPerPay) Indexes() []ent.Index {
	return perTenantRefs("pay", "employment_id", "pay_group", "unit_key", "amount_id", "policy_id", "replaced_by", "origin_book_id", "revision_id")
}

// HcmPerPeriodLock 保存账套内按公司和业务登记的期间闭锁版本。
type HcmPerPeriodLock struct{ ent.Schema }

// Annotations 规定期间闭锁的物理表名。
func (HcmPerPeriodLock) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_period_lock", "期间闭锁")
}

// Fields 闭锁自生效时刻起按期间有效，撤销后旧版仅供历史回查。
func (HcmPerPeriodLock) Fields() []ent.Field {
	cols := append(hcmBookFields(), hcmVersioned()...)
	cols = append(cols, perDays()...)
	return append(cols,
		hcmText("company_key", "所属公司", 64), hcmText("business_code", "业务编码", 64),
		field.Int64("policy_id").Positive().Comment("核准政策"),
		field.Time("activated_at").Comment("生效时刻"),
		field.Time("revoked_at").Optional().Nillable().Comment("撤销时刻"),
		hcmText("proof_key", "核准凭据键", 128),
	)
}

// Indexes 关联列按企业和账套反查，闭锁历史按生效时刻扫描。
func (HcmPerPeriodLock) Indexes() []ent.Index {
	keys := perBookRefs("period_lock", "company_key", "business_code", "policy_id", "proof_key")
	return append(keys, index.Fields("tenant_id", "book_id", "activated_at", "id").StorageKey("ix_per_period_lock_activated"))
}
