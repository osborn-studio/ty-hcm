// HCM 公共存储约定。平台主键以正整数存储，业务主键由数据库生成。
package schema

import (
	"encoding/json"
	"fmt"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// hcmTable 统一物理表名和中文注释。
func hcmTable(name, comment string) []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: name}, entsql.WithComments(true), schema.Comment(comment)}
}

// hcmPlatformKey 以指定的平台标识作为扩展表主键，不生成新平台编号。
func hcmPlatformKey(column, comment string) ent.Field {
	auto := false
	return field.Int64("id").StorageKey(column).Range(1, 4294967295).Immutable().
		Annotations(entsql.Annotation{Incremental: &auto}).Comment(comment)
}

// hcmPlatform 平台逻辑引用保留 uint32 范围，不接受默认租户零。
func hcmPlatform(name, comment string) ent.Field {
	return field.Int64(name).Range(1, 4294967295).Comment(comment)
}

// hcmOptionalPlatform 可选平台标识以空值表示未指派。
func hcmOptionalPlatform(name, comment string) ent.Field {
	return field.Int64(name).Range(1, 4294967295).Optional().Nillable().Comment(comment)
}

// hcmMoment 新建记录默认按服务时刻填充，数据库也保留同等默认值。
func hcmMoment(name, comment string) ent.Field {
	return field.Time(name).Default(time.Now).Annotations(entsql.DefaultExpr("CURRENT_TIMESTAMP")).Comment(comment)
}

// hcmDate 业务自然日不附带时区和时分秒。
func hcmDate(name, comment string, optional bool) ent.Field {
	f := field.Time(name).SchemaType(map[string]string{dialect.Postgres: "date"}).Comment(comment)
	if optional {
		f.Optional().Nillable()
	}
	return f
}

// hcmJSON 按契约保留原始结构，字段校验在服务端处理。
func hcmJSON(name, comment string) ent.Field {
	return field.JSON(name, json.RawMessage{}).SchemaType(map[string]string{dialect.Postgres: "jsonb"}).Comment(comment)
}

// hcmText 限制数据库字符数，避免将中文字符长度误认为 UTF-8 字节数。
func hcmText(name, comment string, size int) ent.Field {
	return field.String(name).NotEmpty().MaxRuneLen(size).SchemaType(hcmVarchar(size)).Comment(comment)
}

// hcmVersioned 维护记录版本与更新时间。仓储在同一条条件更新中推进版本。
func hcmVersioned() []ent.Field {
	return []ent.Field{
		field.Int64("version").Positive().Default(1).Comment("并发控制版本"),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now).
			Annotations(entsql.DefaultExpr("CURRENT_TIMESTAMP")).Comment("更新时间"),
	}
}

// hcmIdentity 新增记录标识及创建时间。
func hcmIdentity() []ent.Field {
	return []ent.Field{
		field.Int64("id").Positive().Immutable().Comment("业务记录标识"),
		hcmMoment("created_at", "创建时间"),
	}
}

// hcmWindow 授权区间含开始不含结束，撤销时间只缩短有效期。
func hcmWindow() []ent.Field {
	return []ent.Field{
		field.Time("valid_from").Comment("起始时刻"),
		field.Time("valid_until").Comment("失效时刻"),
		field.Time("revoked_at").Optional().Nillable().Comment("撤销生效时刻"),
	}
}

// hcmBookFields 企业、账套及身份列。
func hcmBookFields() []ent.Field {
	return append(hcmIdentity(), hcmPlatform("tenant_id", "企业标识"), field.Int64("book_id").Positive().Comment("账套标识"))
}

// hcmBookIndexes 为企业账套复合外键提供唯一目标。
func hcmBookIndexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "id").Unique(),
		index.Fields("tenant_id", "book_id", "id").Unique(),
	}
}

// hcmUniqueWhere 添加条件唯一索引。
func hcmUniqueWhere(name, filter string, columns ...string) ent.Index {
	return index.Fields(columns...).Unique().StorageKey(name).Annotations(entsql.IndexWhere(filter))
}

// hcmVarchar 让 PostgreSQL 字符数与业务校验保持一致。
func hcmVarchar(size int) map[string]string {
	return map[string]string{dialect.Postgres: fmt.Sprintf("varchar(%d)", size)}
}

// hcmDefault 初始状态只接受非空值。
func hcmDefault(name, comment, initial string) ent.Field {
	return field.String(name).NotEmpty().MaxRuneLen(24).SchemaType(hcmVarchar(24)).Default(initial).Comment(comment)
}

// hcmOptionalText 未提供内容时保持空值。
func hcmOptionalText(name, comment string, size int) ent.Field {
	return field.String(name).MaxRuneLen(size).SchemaType(hcmVarchar(size)).Optional().Nillable().Comment(comment)
}

// hcmDigest 固定长度的内容摘要。
func hcmDigest(name, comment string) ent.Field {
	return field.String(name).MinLen(64).MaxLen(64).SchemaType(hcmDigestType()).Comment(comment)
}

// hcmDigestType 各处摘要列共用同一种定长类型。
func hcmDigestType() map[string]string { return map[string]string{dialect.Postgres: "char(64)"} }
