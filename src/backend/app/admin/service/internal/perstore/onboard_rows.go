// Package perstore 在调用方事务内写入入职人事行，不提交、回滚或处理其他业务表。
package perstore

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	// 仅使用调用方事务和既有领域规则。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrOnboardTransaction 表示入职行缺少调用方提供的事务。
var ErrOnboardTransaction = errors.New("入职行必须在调用方事务内写入")

// OnboardRows 是已经由外层核准的入职事务行。
type OnboardRows struct {
	additional   bool       // 只由 InsertAdditional 标记，不能从止日推定类型
	Until        *time.Time // 非主职的首个失效日
	Tenant       int64      // 企业标识
	Book         int64      // 原办理账套
	Revision     int64      // 核准修订
	PersonID     int64      // 自然人标识
	EventID      int64      // 生效事件标识
	OrgID        int64      // 主职组织标识
	DepartmentID *int64     // 核准岗位的实际部门
	SupervisorID *int64     // 当日有效的直接上级
	PlannedUntil *time.Time // 试用期结束次日，仅用于提醒
	Day          time.Time  // 实际到岗日
	Company      string     // 实际雇主及工号公司域
	// 用工关系依据和员工原文编号。
	Relation     string // 用工关系类型
	Proof        string // 核准依据
	Status       string // 首个试用或正式状态
	StaffNo      string // 公司工号原文
	EmploymentNo string // 服务端分配的雇佣号
	Segment      string // 预留任职段号
	Worksite     string // 实际工作地
	Zone         string // 属地时区
	Position     string // 实际岗位
	Share        string // 核准份额
	// 核准份额、名额以及发薪依据。
	FTE       string // 全职当量十进制原文
	Quota     string // 批准名额
	Occupancy string // 占用凭证
	ExemptRef *int64 // 调入免占依据，仍保留独立的占用凭证键
	PayGroup  string // 工资组
	Payor     string // 发薪主体
	Currency  string // 三位大写币种
}

// Insert 按雇佣、状态、首个主职、公司工号的顺序写入，任一失败均返回零回执。
func (r OnboardRows) Insert(ctx context.Context, tx *ent.Tx) (employment, segment int64, err error) {
	if err = r.checkTx(tx); err != nil {
		return 0, 0, err
	}

	// 后续每一步失败都清除前序主键，由外层统一回滚事务。
	if employment, err = r.insertEmployment(ctx, tx); err != nil {
		return 0, 0, err
	}
	if err = r.insertStatus(ctx, tx, employment); err != nil {
		return 0, 0, err
	}
	// 后续写入使用同一份已核准关系。
	if segment, err = r.InsertPrimary(ctx, tx, employment); err != nil {
		return 0, 0, err
	}
	if err = r.insertStaff(ctx, tx); err != nil {
		return 0, 0, err
	}
	return employment, segment, nil
}

// checkTx 合法输入仍须由外层提供有效事务。
func (r OnboardRows) checkTx(tx *ent.Tx) error {
	if err := r.valid(); err != nil {
		return err
	}
	if tx == nil {
		return ErrOnboardTransaction
	}
	return nil
}

// valid 校验结构参数，外层仍负责审批、业务依据及实际占用核验。
func (r OnboardRows) valid() error {
	// 标识、日期、文本键必须符合存储边界。
	if !r.validIDs() || r.Day.IsZero() || !r.validText() {
		return roles.ErrInvalid
	}
	// 首个状态、FTE 与币种只接受明确枚举或十进制原文。
	if (r.Status != "PROBATION" && r.Status != "REGULAR") || orgfacts.ValidateQuantity(r.FTE) != nil || !onboardCurrency(r.Currency) {
		return roles.ErrInvalid
	}
	return nil
}

// validIDs 校验正数标识及平台 uint32 范围。
func (r OnboardRows) validIDs() bool {
	return r.Tenant > 0 && r.Tenant <= math.MaxUint32 && r.Book > 0 && r.Revision > 0 &&
		r.PersonID > 0 && r.EventID > 0 && r.OrgID > 0 && r.OrgID <= math.MaxUint32
}

// validText 校验所有必填文本，工号和依据按其数据库长度保留原文。
func (r OnboardRows) validText() bool {
	return onboardText(r.Relation, 24) && onboardText(r.Proof, 128) && keys(r.StaffNo) &&
		keys(r.Company, r.EmploymentNo, r.Segment, r.Worksite, r.Zone, r.Position, r.Share,
			r.Quota, r.Occupancy, r.PayGroup, r.Payor)
}

// onboardText 拒绝空值、控制字符、非规范首尾空白和超长文本。
func onboardText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		strings.IndexFunc(value, unicode.IsControl) < 0 && utf8.RuneCountInString(value) <= limit
}

// onboardCurrency 只接受三位 ASCII 大写币种。
func onboardCurrency(value string) bool {
	if len(value) != 3 {
		return false
	}
	// 逐字节核对，避免 Unicode 字母混入固定币种列。
	for i := range len(value) {
		if value[i] < 'A' || value[i] > 'Z' {
			return false
		}
	}
	return true
}

// insertEmployment 创建一次真实用工关系并返回数据库主键。
func (r OnboardRows) insertEmployment(ctx context.Context, tx *ent.Tx) (int64, error) {
	row, err := tx.HcmPerEmployment.Create().SetTenantID(r.Tenant).SetValidFrom(r.Day).
		SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetEmploymentNo(r.EmploymentNo).
		SetPersonID(r.PersonID).SetEmployerKey(r.Company).SetRelationKind(r.Relation).
		SetRelationProof(r.Proof).SetLastEventID(r.EventID).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// insertStatus 创建首个 STATUS 轴试用或正式状态。
func (r OnboardRows) insertStatus(ctx context.Context, tx *ent.Tx, employment int64) error {
	return tx.HcmPerTerm.Create().SetTenantID(r.Tenant).SetValidFrom(r.Day).
		SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetEmploymentID(employment).
		SetAxis("STATUS").SetValueKey(r.Status).SetNillablePlannedUntil(r.PlannedUntil).SetProofRef(r.Proof).Exec(ctx)
}

// InsertPrimary 创建首个 PRIMARY 主职段并返回数据库主键。
func (r OnboardRows) InsertPrimary(ctx context.Context, tx *ent.Tx, employment int64) (int64, error) {
	if r.Until != nil {
		return 0, roles.ErrInvalid
	}
	return r.insertAssignment(ctx, tx, employment, nil)
}

// InsertAdditional 支援必须给出原段，独立兼职只有自己的核准份额。
func (r OnboardRows) InsertAdditional(ctx context.Context, tx *ent.Tx, employment int64, parent *int64) (int64, error) {
	if r.Until != nil && !r.Day.Before(*r.Until) || parent != nil && (*parent <= 0 || r.Until == nil) {
		return 0, roles.ErrInvalid
	}
	r.additional = true
	return r.insertAssignment(ctx, tx, employment, parent)
}

// insertAssignment 复用同一批受控字段，禁止从请求推断组织或核准额。
func (r OnboardRows) insertAssignment(ctx context.Context, tx *ent.Tx, employment int64, parent *int64) (int64, error) {
	if tx == nil || employment <= 0 || !r.validIDs() || r.Day.IsZero() {
		return 0, roles.ErrInvalid
	}
	// 同一笔任职同时固定名额、支付责任和依据。
	if r.ExemptRef != nil && (r.Relation != "LABOR" || *r.ExemptRef <= 0 || parent != nil || !r.additional && r.Until != nil) {
		return 0, roles.ErrInvalid
	}
	// 首职记录核准的上级与部门，旧来源没有的字段保持空值。
	row, err := tx.HcmPerSegment.Create().SetTenantID(r.Tenant).SetValidFrom(r.Day).
		SetNillableDepartmentID(r.DepartmentID).SetNillableSupervisorID(r.SupervisorID).
		SetSeatExempt(r.ExemptRef != nil).SetNillableExemptRef(r.ExemptRef).
		SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetSegmentNo(r.Segment).
		SetEmploymentID(employment).SetKind(r.assignmentKind(parent)).SetNillableParentID(parent).SetNillableValidUntil(r.Until).SetOrgID(r.OrgID).SetWorksiteKey(r.Worksite).
		SetSiteZone(r.Zone).SetPositionKey(r.Position).SetShareKey(r.Share).SetFte(r.FTE).
		SetQuotaKey(r.Quota).SetOccupancyKey(r.Occupancy).SetPayGroup(r.PayGroup).
		SetPayorKey(r.Payor).SetCurrency(r.Currency).SetProofRef(r.Proof).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// assignmentKind 兼岗可长期有效，支援必须有派出原段。
func (r OnboardRows) assignmentKind(parent *int64) string {
	if parent != nil {
		return "SECONDMENT"
	}
	if r.additional {
		return "PART_TIME"
	}
	return "PRIMARY"
}

// insertStaff 最后写入公司域 STAFF 工号，来源域固定为 staff。
func (r OnboardRows) insertStaff(ctx context.Context, tx *ent.Tx) error {
	return tx.HcmPerIdentifier.Create().SetTenantID(r.Tenant).SetValidFrom(r.Day).
		SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetPersonID(r.PersonID).
		SetKind("STAFF").SetNamespace(r.Company).SetSourceKey("staff").
		SetValueKey(r.StaffNo).SetProofRef(r.Proof).Exec(ctx)
}
