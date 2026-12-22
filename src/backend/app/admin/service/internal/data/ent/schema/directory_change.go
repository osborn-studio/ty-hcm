// 目录操作结果与幂等请求的不可变记录。
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"time"
)

// DirectoryChange 提交成功才生成新版本。
type DirectoryChange struct{ ent.Schema }

// Fields 保留操作人、对象和摘要，不保存原始账号资料或凭据。
func (DirectoryChange) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").Comment("提交版本"),
		field.Uint32("tenant_id").Immutable().Comment("客户标识"),
		field.Uint32("actor_id").Immutable().Comment("操作者"),
		field.Uint32("object_id").Immutable().Comment("目标编号"),
		field.String("resource").Immutable().MaxLen(20).Comment("资源类型"),
		field.String("action").Immutable().MaxLen(12).Comment("创建或更新"),
		field.String("request_key").Immutable().NotEmpty().MaxLen(128).Comment("请求标识"),
		field.String("digest").Immutable().MaxLen(64).Comment("请求摘要"),
		field.Time("created_at").Immutable().Default(time.Now).Comment("提交时间"),
	}
}

// Indexes 重复请求只能生效一次，版本按客户和目标对象定位。
func (DirectoryChange) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "actor_id", "request_key").Unique(),
		index.Fields("tenant_id", "resource", "object_id", "id"),
	}
}
