// 公司和工作主号、岗位版本与工资切片实证。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmPerStaffUse 保存历史工号用途。
type HcmPerStaffUse struct{ ent.Schema }

// Annotations 规定历史工号用途的物理表名。
func (HcmPerStaffUse) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_staff_use", "历史工号用途")
}

// Fields 定义历史工号用途的归属和业务字段。
func (HcmPerStaffUse) Fields() []ent.Field {
	cols := perTenantFields()
	cols = append(cols, hcmVersioned()...)
	cols = append(cols, perDays()...)
	cols = append(cols, perOrigin()...)
	return append(cols,
		hcmText("company_key", "公司键", 64), field.Int64("person_id").Positive().Comment("当前人员根"),
		field.Int64("employment_id").Positive().Optional().Nillable().Comment("归属工作"), field.Int64("owner_id").Positive().Comment("原始号主"),
		field.Int64("identifier_id").Positive().Optional().Nillable().Comment("号码来源"), hcmText("role", "工号用途", 24),
		field.Int64("replaced_by").Positive().Optional().Nillable().Comment("替代修订"),
	)
}

// Indexes 约束历史工号用途的业务键并支持关联反查。
func (HcmPerStaffUse) Indexes() []ent.Index {
	keys := perTenantRefs("staff_use", "company_key", "person_id", "employment_id", "identifier_id", "replaced_by", "revision_id", "origin_book_id")
	return append(keys,
		index.Fields("tenant_id", "owner_id", "valid_from").StorageKey("ix_per_staff_use_owner"),
	)
}

// HcmPerPostVersion 保存核准岗位版本。
type HcmPerPostVersion struct{ ent.Schema }

// Annotations 规定核准岗位版本的物理表名。
func (HcmPerPostVersion) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_post_version", "核准岗位版本")
}

// Fields 定义核准岗位版本的归属和业务字段。
func (HcmPerPostVersion) Fields() []ent.Field {
	cols := append(perTenantFields(), perDays()...)
	return append(cols,
		field.Int64("policy_id").Positive().Comment("政策版本"), hcmText("company_key", "公司键", 64),
		hcmText("employer_key", "雇主键", 64), field.Int64("book_id").Positive().Comment("账套"),
		hcmPlatform("org_id", "所在组织"), field.Int64("org_version_id").Positive().Comment("组织版本"),
		hcmPlatform("department_id", "所属部门"), hcmText("position_key", "岗位键", 64),
		hcmPlatform("position_id", "平台岗位"), hcmOptionalText("reports_to", "上级岗位", 64),
		// 保留核准岗位版本对应的业务依据。
		hcmText("location_key", "工作地", 64), hcmText("quota_key", "稳定额度键", 64),
		field.Int64("replaced_by").Positive().Optional().Nillable().Comment("替代政策"),
	)
}

// Indexes 约束核准岗位版本的业务键并支持关联反查。
func (HcmPerPostVersion) Indexes() []ent.Index {
	keys := perTenantRefs("post_version", "policy_id", "company_key", "employer_key", "book_id", "org_id", "org_version_id", "department_id", "position_key", "position_id", "location_key", "quota_key", "replaced_by")
	return append(keys,
		index.Fields("tenant_id", "reports_to", "valid_from").StorageKey("ix_per_post_version_reports"),
	)
}

// HcmPerSliceProof 保存签发片关联实证。
type HcmPerSliceProof struct{ ent.Schema }

// Annotations 规定签发片关联实证的物理表名。
func (HcmPerSliceProof) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_slice_proof", "签发片关联实证")
}

// Fields 定义签发片关联实证的归属和业务字段。
func (HcmPerSliceProof) Fields() []ent.Field {
	cols := hcmBookFields()
	return append(cols,
		field.Int64("slice_id").Positive().Comment("签发片"), field.Int64("pay_id").Positive().Comment("待遇版本"),
		field.Int64("use_id").Positive().Comment("工作主号版本"), field.Int64("revision_id").Positive().Comment("生效修订"),
		hcmJSON("source_rows", "来源行清单"), hcmRegistrationDigest("basis_digest", "依据摘要", false),
	)
}

// Indexes 约束签发片关联实证的业务键并支持关联反查。
func (HcmPerSliceProof) Indexes() []ent.Index {
	keys := perBookRefs("slice_proof", "pay_id", "use_id", "revision_id")
	return append(keys,
		index.Fields("tenant_id", "book_id", "slice_id").Unique().StorageKey("ux_per_slice_proof_slice"),
	)
}
