package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// Subject 受试记录表(sys_dat_subjects)。
// 受试者在某活动的身份与数据载体:HS 号 + 知情同意留痕 + 问卷绑定 + 基础信息 + 旅程状态(DAT 扩展)。
// ⚠️ 关系(wechat_user_id/questionnaire_id)在 service 层组装,不靠 ent edges(对齐 QUE 范式);
// tenant_id 由 service 显式写入(SystemViewer 绕过 TenantPrivacy 不自动注入)。
// DAT 扩展列全部 Optional/带默认值:存量行零迁移,"先签到后补录"流程决定基础信息不能 NOT NULL。
type Subject struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (Subject) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_dat_subjects",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("受试者签到表"),
	}
}

// Fields 业务字段。
func (Subject) Fields() []ent.Field {
	return []ent.Field{
		// HS 受试者编号(服务端 crypto/rand 生成,^HS-\d{8}$,全局唯一)
		field.String("subject_no").
			NotEmpty().
			Comment("HS受试者编号(服务端生成,全局唯一)"),

		// 受试者 user.id(微信登录用户,逻辑 FK→user.id)
		field.Uint32("wechat_user_id").
			Comment("受试者用户ID(逻辑FK→user.id)"),

		// 活动场次 ID(ACT 未建时为空,按 activity_code 关联)
		field.Uint32("activity_id").
			Optional().
			Nillable().
			Comment("活动场次ID(ACT未建时为空)"),

		// 活动入场编码(扫活动二维码解析,签到幂等键之一)
		field.String("activity_code").
			NotEmpty().
			Comment("活动入场编码(签到幂等键)"),

		// 本次签到绑定的问卷(check-in 时写入,提交时 path 问卷须一致)
		field.Uint32("questionnaire_id").
			Comment("本次签到绑定的问卷ID"),

		// 知情同意时间(空=已签到未同意;非空=已同意,幂等不重写)
		field.Time("consent_at").
			Optional().
			Nillable().
			Comment("知情同意时间(空=未同意)"),

		// 同意的隐私政策版本(签到时锁定,不随升级强制重同意)
		field.String("consent_policy_version").
			Optional().
			Nillable().
			Comment("同意的隐私政策版本"),

		// 姓名(后台补录,空串=待补录,DQ-05 标识依据)
		field.String("name").
			Optional().
			Default("").
			MaxLen(50).
			Comment("姓名(空串=待补录)"),

		// 年龄 0~150(Service 校验;NULL=未填)
		field.Uint32("age").
			Optional().
			Nillable().
			Comment("年龄(0~150,NULL=未填)"),

		// 性别(默认未知)
		field.Enum("gender").
			NamedValues(
				"Male", "MALE",
				"Female", "FEMALE",
				"Unknown", "UNKNOWN",
			).
			Default("UNKNOWN").
			Comment("性别(MALE/FEMALE/UNKNOWN)"),

		// 联系方式(大陆手机号 ^1\d{10}$ 由 Service 校验;列表默认脱敏)
		field.String("phone").
			Optional().
			Default("").
			MaxLen(20).
			Comment("联系方式(手机号,列表默认脱敏)"),

		// 是否接受回访(NULL=未知,三态展示,SM-04 消费)
		field.Bool("accept_follow_up").
			Optional().
			Nillable().
			Comment("是否接受回访(NULL=未知)"),

		// 旅程状态(总 PRD §4.2 十态全集一次预留,本期仅前 4 态可达;
		// 禁直写:唯一入口 AdvanceJourney 条件推进,rank 序=枚举声明序)
		field.Enum("journey_status").
			NamedValues(
				"Registered", "REGISTERED",
				"Surveyed", "SURVEYED",
				"Testing", "TESTING",
				"Tested", "TESTED",
				"Reported", "REPORTED",
				"PendingFollowUp", "PENDING_FOLLOW_UP",
				"Reserved", "RESERVED",
				"Verified", "VERIFIED",
				"Purchased", "PURCHASED",
				"Closed", "CLOSED",
			).
			Default("REGISTERED").
			Comment("旅程状态(十态全集预留,本期至TESTED)"),

		// 筛查时间="完成检测"动作时刻(SR-4,系统写入不可编辑)
		field.Time("screened_at").
			Optional().
			Nillable().
			Comment("筛查时间(完成检测时刻,系统写入)"),

		// 乐观锁版本号(BR-06,编辑/完成检测携带比对,命名对齐 QUE/TST lock_version)
		field.Uint32("lock_version").
			Default(0).
			Comment("乐观锁版本号(BR-06)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户(无 IsEnabled——受试者无启用态)。
func (Subject) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Indexes 签到幂等 + HS 号唯一 + 租户/归属查询。
func (Subject) Indexes() []ent.Index {
	return []ent.Index{
		// 签到幂等:同活动同微信用户仅一个受试者号
		index.Fields("activity_code", "wechat_user_id").
			Unique().
			StorageKey("uix_sys_dat_subjects_activity_wechat"),
		// HS 号全局唯一(生成冲突重试≤3 的 DB 兜底)
		index.Fields("subject_no").
			Unique().
			StorageKey("uix_sys_dat_subjects_subject_no"),
		// 租户维度聚合
		index.Fields("tenant_id").
			StorageKey("idx_sys_dat_subjects_tenant_id"),
		// 归属校验 + 未来"我的历史"
		index.Fields("wechat_user_id").
			StorageKey("idx_sys_dat_subjects_wechat_user_id"),
		// DAT-01 场次列表主查询(租户内按场次过滤)
		index.Fields("tenant_id", "activity_code").
			StorageKey("idx_sys_dat_subjects_tenant_activity"),
	}
}
