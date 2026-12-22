// 文件受理与分段名册按企业账套隔离，明文及实际文件由受保护存储保管。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// batchVersioned 包括企业、办理账套、乐观锁和更新时间。
func batchVersioned() []ent.Field { return append(hcmBookFields(), hcmVersioned()...) }

// batchRef 已受理或签发后的引用不得重新指向别的原件。
func batchRef(name, note string) ent.Field {
	return field.Int64(name).Positive().Immutable().Comment(note)
}

// batchDate 不可选时点由事务内核定，不自动补办。
func batchDate(name, note string) ent.Field {
	return field.Time(name).Optional().Nillable().Comment(note)
}

// HcmPerBatch 冻结原受理与范围，已知结果复用原命令。
type HcmPerBatch struct{ ent.Schema }

// Annotations 映射人事文件批次。
func (HcmPerBatch) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_batch", "人事文件批次")
}

// Fields 冻结原受理与范围，已知结果复用原命令。
func (HcmPerBatch) Fields() []ent.Field {
	return append(batchVersioned(),
		hcmText("kind", "导入导出或工资预检", 24),
		hcmPlatform("owner_id", "原发起账号"),
		batchRef("binding_id", "原人员绑定"),
		batchRef("command_id", "受理命令"),
		hcmText("scope_digest", "同类任务范围摘要", 64),
		field.Int64("snapshot_version").NonNegative().Immutable().Comment("读取事实版本"),
		hcmJSON("criteria", "冻结筛选模板及授权引用"),
		// 以下项目随同一版本一并核实。
		hcmText("digest", "输入摘要", 64),
		hcmText("state", "任务阶段", 24),
		field.Time("expires_at").Comment("办理或取件截止"),
		batchDate("finished_at", "终结时刻"),
		batchDate("lease_until", "处理租期终点"),
	)
}

// Indexes 人事文件批次始终使用企业及办理账套前缀。
func (HcmPerBatch) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "command_id").Unique().StorageKey("ux_per_batch_command"),
		hcmUniqueWhere("ux_per_batch_active", "state IN ('RECEIVED','CHECKING','PROCESSING')", "tenant_id", "book_id", "kind", "scope_digest"),
		index.Fields("tenant_id", "book_id", "owner_id", "created_at", "id").StorageKey("ix_per_batch_owner"),
	)
}

// HcmPerGroup 独立选择的业务组只关联同账套同一修订。
type HcmPerGroup struct{ ent.Schema }

// Annotations 映射人事独立提交组。
func (HcmPerGroup) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_group", "人事独立提交组")
}

// Fields 独立选择的业务组只关联同账套同一修订。
func (HcmPerGroup) Fields() []ent.Field {
	return append(batchVersioned(),
		batchRef("batch_id", "文件批次"),
		hcmText("group_key", "独立提交键", 128),
		hcmText("digest", "规范化组摘要", 64),
		hcmText("state", "独立受理状态", 24),
		batchDate("selected_at", "明确选择时刻"),
		field.Int64("case_id").Positive().Optional().Nillable().Comment("生成原单"),
		field.Int64("revision_id").Positive().Optional().Nillable().Comment("原单修订"),
		// 以下项目随同一版本一并核实。
		hcmOptionalText("issue_code", "核验原因码", 64),
	)
}

// Indexes 人事独立提交组始终使用企业及办理账套前缀。
func (HcmPerGroup) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "batch_id", "group_key").Unique().StorageKey("ux_per_group_key"),
		index.Fields("tenant_id", "book_id", "batch_id", "state", "id").StorageKey("ix_per_group_state"),
	)
}

// HcmPerItem 错误行只保留安全定位及受控内容引用。
type HcmPerItem struct{ ent.Schema }

// Annotations 映射人事文件来源行。
func (HcmPerItem) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_item", "人事文件来源行")
}

// Fields 错误行只保留安全定位及受控内容引用。
func (HcmPerItem) Fields() []ent.Field {
	return append(hcmBookFields(),
		batchRef("group_id", "独立提交组"),
		hcmText("source_system", "业务来源系统", 64),
		hcmText("source_kind", "原始业务类别", 24),
		hcmText("source_key", "来源行键", 128),
		hcmText("source_version", "原件版本", 64),
		hcmText("sheet_key", "工作表键", 128),
		field.Int32("row_no").Positive().Comment("原行号"),
		// 以下项目随同一版本一并核实。
		hcmText("digest", "标准内容摘要", 64),
		hcmText("data_ref", "受保护内容引用", 128),
		hcmJSON("issues", "列号错误码及处理方式"),
	)
}

// Indexes 人事文件来源行始终使用企业及办理账套前缀。
func (HcmPerItem) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "group_id", "sheet_key", "row_no").Unique().StorageKey("ux_per_item_row"),
		index.Fields("tenant_id", "book_id", "source_system", "source_kind", "source_key", "source_version").StorageKey("ix_per_item_source"),
	)
}

// HcmPerArtifact 生成版本与签发清单独立保留。
type HcmPerArtifact struct{ ent.Schema }

// Annotations 映射人事批次文件。
func (HcmPerArtifact) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_artifact", "人事批次文件")
}

// Fields 生成版本与签发清单独立保留。
func (HcmPerArtifact) Fields() []ent.Field {
	return append(batchVersioned(),
		batchRef("batch_id", "文件批次"),
		hcmText("kind", "核准文件类别", 24),
		hcmPlatform("file_id", "受控文件标识"),
		hcmText("file_version", "文件版本", 64),
		hcmText("digest", "文件内容摘要", 64),
		hcmJSON("manifest", "生成授权依赖及列清单"),
		hcmText("state", "文件取件及留存状态", 24),
		// 以下项目随同一版本一并核实。
		batchDate("expires_at", "取件截止"),
		hcmOptionalText("archive_ref", "签发归档凭证", 128),
	)
}

// Indexes 人事批次文件始终使用企业及办理账套前缀。
func (HcmPerArtifact) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "batch_id", "kind", "file_id", "file_version").Unique().StorageKey("ux_per_artifact_file"),
		index.Fields("tenant_id", "book_id", "state", "expires_at", "id").StorageKey("ix_per_artifact_state"),
	)
}

// HcmPerSlice 保留有效交集与主核算依据，读取时不回算历史。
type HcmPerSlice struct{ ent.Schema }

// Annotations 映射名册签发切片。
func (HcmPerSlice) Annotations() []schema.Annotation {
	return hcmTable("hcm_per_slice", "名册签发切片")
}

// Fields 保留有效交集与主核算依据，读取时不回算历史。
func (HcmPerSlice) Fields() []ent.Field {
	return append(hcmBookFields(),
		batchRef("batch_id", "文件批次"),
		field.Int32("ordinal").Positive().Comment("行序"),
		batchRef("segment_id", "父任职段"),
		batchRef("segment_version", "采用版本"),
		hcmDate("from_day", "交集首日", false),
		hcmDate("until_day", "交集排他截止", false),
		batchRef("primary_book_id", "主核算账套"),
		// 以下项目随同一版本一并核实。
		hcmJSON("basis_ids", "核准依据集合"),
		hcmText("source_ref", "来源原单引用", 128),
		hcmText("row_digest", "行内容摘要", 64),
		hcmText("snapshot_ref", "不可变内容引用", 128),
	)
}

// Indexes 名册签发切片始终使用企业及办理账套前缀。
func (HcmPerSlice) Indexes() []ent.Index {
	return append(hcmBookIndexes(),
		index.Fields("tenant_id", "book_id", "batch_id", "ordinal").Unique().StorageKey("ux_per_slice_ordinal"),
		index.Fields("tenant_id", "book_id", "batch_id", "segment_id", "from_day", "until_day").Unique().StorageKey("ux_per_slice_span"),
		index.Fields("tenant_id", "book_id", "segment_id", "batch_id").StorageKey("ix_per_slice_segment"),
	)
}
