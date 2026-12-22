// 组织历史只引用 Holo 原节点的稳定编号，核准版本与当前展示行分别保存。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmOrgVersion 是同一企业组织沿业务日生效的一条核准修订。
type HcmOrgVersion struct{ ent.Schema }

// Annotations 固定组织历史物理表。
func (HcmOrgVersion) Annotations() []schema.Annotation {
	return hcmTable("hcm_org_version", "企业组织核准版本及生效历史")
}

// Fields 每次核准保留组织版本、原始生效时刻及实际应用时刻。
func (HcmOrgVersion) Fields() []ent.Field {
	cols := append(hcmIdentity(),
		hcmPlatform("tenant_id", "企业标识"), hcmPlatform("org_id", "Holo 组织稳定编号"),
		hcmOptionalPlatform("parent_id", "本期上级组织"), hcmOptionalPlatform("leader_id", "本期负责人账号"),
		hcmOptionalPlatform("merge_id", "合并承接组织"),
		hcmText("kind", "组织业务分类", 20),
		field.String("brand").MaxRuneLen(64).SchemaType(hcmVarchar(64)).Default("").Comment("品牌稳定编码，无品牌时为空串"),
		hcmText("name", "本期组织名称", 120), hcmText("code", "组织业务编码", 64),
		hcmText("status", "核准状态 ON 或 OFF", 16))
	// 业务日与实际生效时刻分别保存，不以执行时间替代批准日期。
	return append(cols, hcmDate("valid_from", "首个生效业务日", false), hcmDate("valid_until", "首个失效业务日，不含", true),
		field.Time("effective_at").Comment("按企业时区核准的原始生效时刻"),
		hcmText("approval_id", "独立核准编号", 128), hcmPlatform("actor_id", "办理账号"),
		hcmText("evidence", "核准材料及来源依据", 500),
		field.Time("applied_at").Optional().Nillable().Comment("实际应用至 Holo 的时刻，空值表示待应用"))
}

// Indexes 同日及同一审批只能发布一版，待生效队列按企业查询。
func (HcmOrgVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "org_id", "valid_from").Unique().StorageKey("ux_hcm_org_version_day"),
		index.Fields("tenant_id", "approval_id").Unique().StorageKey("ux_hcm_org_version_approval"),
		index.Fields("tenant_id", "applied_at", "effective_at").StorageKey("ix_hcm_org_version_due"),
	}
}
