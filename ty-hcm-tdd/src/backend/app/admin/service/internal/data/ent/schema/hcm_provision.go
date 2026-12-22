// 企业一次开通的稳定映射和核准回执。失败时整笔开通事务回滚。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HcmProvision 一个稳定客户对应一个隔离租户、一棵树和一个初始账套。
type HcmProvision struct{ ent.Schema }

// Annotations 固定企业开通记录的物理表名。
func (HcmProvision) Annotations() []schema.Annotation {
	return hcmTable("hcm_provision", "企业开通映射及原核准回执")
}

// Fields 共同资料以根组织为准。这里只保留稳定编号、核准依据和提交摘要。
func (HcmProvision) Fields() []ent.Field {
	return append(hcmIdentity(),
		hcmPlatform("tenant_id", "隔离租户标识"),
		hcmPlatform("root_org_id", "顶层组织标识"),
		field.Int64("initial_book_id").Positive().Comment("初始账套标识"),
		hcmPlatform("admin_user_id", "首管账号标识"),
		hcmText("state", "开通状态", 20),
		hcmText("kind", "集团或单体", 20),
		hcmText("time_zone", "初始时区", 64),
		hcmText("customer_key", "核准客户稳定标识", 64),
		hcmText("request_key", "开通请求号", 128),
		hcmText("operator", "开通人标识", 100),
		hcmText("evidence", "核准来源及批准号", 500),
		hcmText("digest", "脱敏申请摘要", 64))
}

// Indexes 并发提交不得重复建档或将其他客户的编号再次关联。
func (HcmProvision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("customer_key").Unique(),
		index.Fields("request_key").Unique(),
		index.Fields("tenant_id").Unique(),
		index.Fields("root_org_id").Unique(),
		index.Fields("initial_book_id").Unique(),
	}
}
