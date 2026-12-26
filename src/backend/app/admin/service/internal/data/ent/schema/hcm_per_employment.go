// 人事雇佣与任职按企业生效，办理来源单独记录账套和修订。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// perEffective 汇集人事业务表的企业、期间和原单列。
func perEffective() []ent.Field {
	cols := append(perTenantFields(), perDays()...)
	return append(cols, perOrigin()...)
}

// HcmPerEmployment 一次真实用工关系。复聘使用新的雇佣号。
type HcmPerEmployment struct{ ent.Schema }

// Annotations 映射企业雇佣关系。
func (HcmPerEmployment) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_employment", "人员雇佣关系")
}

// Fields 只关联自然人，不依赖平台账号及其登录状态。
func (HcmPerEmployment) Fields() []ent.Field {
	cols := append(perEffective(), hcmVersioned()...)
	return append(cols,
		hcmText("employment_no", "雇佣号", 64),
		field.Int64("person_id").Positive().Comment("归属人员"),
		hcmText("employer_key", "实际雇主", 64),
		hcmText("relation_kind", "关系类型", 24),
		hcmText("relation_proof", "独立用工凭证", 128),
		hcmOptionalText("exit_ref", "离职原单", 128),
		field.Int64("last_event_id").Positive().Comment("最新生效事件"),
		hcmDate("hired_on", "真实入职日", true),
		hcmOptionalText("episode_key", "原始报到键", 64),
	)
}

// Indexes 限制凭证重复采用，支持观察日、归属人与雇主查询。
func (HcmPerEmployment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		hcmUniqueWhere("ux_per_employment_episode", "episode_key IS NOT NULL", "tenant_id", "episode_key"),
		index.Fields("tenant_id", "employment_no").Unique().StorageKey("ux_per_employment_number"),
		index.Fields("tenant_id", "employer_key", "relation_proof").Unique().StorageKey("ux_per_employment_proof"),
		index.Fields("tenant_id", "person_id", "employer_key", "valid_from", "valid_until").StorageKey("ix_per_employment_dates"),
	}
}

// HcmPerSegment 保存正式主职、兼职和派出支援的时间段。
type HcmPerSegment struct{ ent.Schema }

// Annotations 映射企业任职段。
func (HcmPerSegment) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_segment", "人事任职段")
}

// Fields 人事任职引用 Holo 的组织稳定标识，与平台账号部门分离。
func (HcmPerSegment) Fields() []ent.Field {
	cols := append(perEffective(), hcmVersioned()...)
	cols = append(cols,
		hcmText("segment_no", "稳定任职段号", 64),
		field.Int64("employment_id").Positive().Comment("对应雇佣"),
		hcmText("kind", "任职类型", 24),
		field.Int64("parent_id").Positive().Optional().Nillable().Comment("原派出段"),
		hcmPlatform("org_id", "所属组织"),
		hcmText("worksite_key", "实际工作地", 64),
		hcmText("site_zone", "属地时区", 64),
		hcmText("position_key", "实际岗位", 64),
	)
	return append(cols, perSegmentTerms()...)
}

// perReplaced 标记历史版本，不删除原始记录。
func perReplaced() ent.Field {
	return field.Int64("replaced_by").Positive().Optional().Nillable().Comment("替代修订")
}

// perSegmentTerms 冻结核准数量、岗位依据与发薪主体，不存工资明细。
func perSegmentTerms() []ent.Field {
	return []ent.Field{
		hcmText("share_key", "份额标识", 64),
		hcmText("fte", "已核全职当量", 30),
		hcmText("quota_key", "批准名额", 64),
		hcmText("occupancy_key", "占用凭证", 64),
		hcmText("pay_group", "工资组", 64),
		hcmText("payor_key", "发薪主体", 64),
		hcmText("currency", "核准币种", 3),
		hcmText("proof_ref", "核准凭证", 128),
		perReplaced(),
		// 旧段无新组织归属，不自动免占。
		hcmOptionalPlatform("department_id", "归属部门"),
		perOptionalRef("supervisor_id", "主管人员"),
		field.Bool("seat_exempt").Default(false).Comment("是否免占名额"),
		perOptionalRef("exempt_ref", "免占说明引用"),
	}
}

// Indexes 使用同一雇佣下的段标识约束支援与名额引用。
func (HcmPerSegment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "segment_no").Unique().StorageKey("ux_per_segment_number"),
		index.Fields("tenant_id", "id", "segment_no").Unique().StorageKey("ux_per_segment_identity"),
		index.Fields("tenant_id", "employment_id", "id").Unique().StorageKey("ux_per_segment_employment"),
		index.Fields("tenant_id", "org_id", "valid_from", "id").StorageKey("ix_per_segment_org"),
		index.Fields("tenant_id", "employment_id", "valid_from", "id").StorageKey("ix_per_segment_dates"),
		index.Fields("tenant_id", "pay_group", "payor_key", "valid_from", "id").StorageKey("ix_per_segment_pay"),
		index.Fields("tenant_id", "parent_id").StorageKey("ix_per_segment_parent"),
		// 仅补反查，旧任职段与历史份额索引不变。
		index.Fields("tenant_id", "department_id").StorageKey("ix_per_segment_department"),
		index.Fields("tenant_id", "supervisor_id").StorageKey("ix_per_segment_supervisor"),
		index.Fields("tenant_id", "exempt_ref").StorageKey("ix_per_segment_exempt"),
	}
}

// HcmPerBasis 记录任职段在指定期间采用的核准事实版本。
type HcmPerBasis struct{ ent.Schema }

// Annotations 映射企业任职依据。
func (HcmPerBasis) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_basis", "任职核准依据")
}

// Fields 固化来源、版本及相应的结构化事实，保留替代前的引用。
func (HcmPerBasis) Fields() []ent.Field {
	return append(perEffective(),
		field.Int64("segment_id").Positive().Comment("采用该依据的任职段"),
		hcmText("kind", "依据类型", 24),
		hcmText("source_key", "核准来源", 64),
		hcmText("object_key", "受控对象", 64),
		field.Int64("source_version").Positive().Comment("采用版本"),
		hcmText("evidence", "来源凭据", 128),
		hcmJSON("facts", "本期采用的结构化事实"),
		hcmText("digest", "核准内容摘要", 64),
		perReplaced(),
		hcmDefault("proof_schema", "依据格式版本", "LEGACY"),
	)
}

// Indexes 同一修订同一期间不重复采用相同来源。
func (HcmPerBasis) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "segment_id", "kind", "source_key", "object_key", "source_version", "valid_from", "revision_id").Unique().StorageKey("ux_per_basis_source"),
		index.Fields("tenant_id", "kind", "object_key", "valid_from").StorageKey("ix_per_basis_object"),
	}
}

// HcmPerTerm 分别保存试用状态、职级和待遇依据的有效期间。
type HcmPerTerm struct{ ent.Schema }

// Annotations 映射企业雇佣属性。
func (HcmPerTerm) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_term", "雇佣属性历史")
}

// Fields 待遇只允许记录核准引用，工资明细不进入本表。
func (HcmPerTerm) Fields() []ent.Field {
	return append(perEffective(),
		field.Int64("employment_id").Positive().Comment("所属雇佣"),
		hcmText("axis", "状态、职级或待遇依据", 24),
		hcmText("value_key", "状态或受控版本", 64),
		hcmText("proof_ref", "核准证明", 128),
		perReplaced(),
		hcmDate("planned_until", "试用期预计首个失效日", true),
	)
}

// Indexes 期间排他由统一迁移安装。
func (HcmPerTerm) Indexes() []ent.Index {
	return []ent.Index{index.Fields("tenant_id", "id").Unique()}
}

// HcmPerSeat 登记服务端核准的名额单位，区分预占、实际使用及释放。
type HcmPerSeat struct{ ent.Schema }

// Annotations 映射批准名额占用。
func (HcmPerSeat) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_seat", "批准名额占用")
}

// Fields 实占后始终保留所指任职段，历史释放也有据可查。
func (HcmPerSeat) Fields() []ent.Field {
	cols := append(perEffective(), hcmVersioned()...)
	return append(cols,
		hcmText("segment_no", "服务端预留段号", 64),
		hcmText("quota_key", "批准名额", 64),
		hcmText("unit_key", "批准名额中的可占单位", 64),
		hcmText("occupancy_key", "占用凭据", 64),
		hcmText("share_key", "核准份额", 64),
		hcmText("amount", "核准占量", 30),
		hcmText("state", "预占、实占或已释放", 24),
		field.Int64("segment_id").Positive().Optional().Nillable().Comment("实际任职段"),
		hcmOptionalText("release_ref", "核准释放依据", 128),
		field.Time("released_at").Optional().Nillable().Comment("释放时刻"),
		// 旧段占用第一片，完成保护切换后允许同一段分片。
		field.Int32("slice_no").Positive().Default(1).Comment("名额切片序号"),
		perOptionalRef("superseded_by", "替代修订"),
	)
}

// Indexes 同一修订的每个预留段按片唯一。
func (HcmPerSeat) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "revision_id", "segment_no", "slice_no").Unique().StorageKey("ux_per_seat_revision"),
		index.Fields("tenant_id", "segment_no").StorageKey("ix_per_seat_segment"),
		index.Fields("tenant_id", "superseded_by").StorageKey("ix_per_seat_superseded"),
	}
}
