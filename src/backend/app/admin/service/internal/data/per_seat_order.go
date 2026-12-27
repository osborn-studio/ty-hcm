// 企业、岗位、单据、号段、席位依序锁定，所有步骤均参加调用方的送审事务。
package data

import (
	"context"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// SeatDocument 来自同一笔已核准范围的原单，不允许从请求拼装修订。
type SeatDocument struct {
	TenantID   int64 // 当前企业
	BookID     int64 // 原单账套
	CaseID     int64 // 业务原单
	RevisionID int64 // 当前修订
}

// SeatJob 从冻结的岗位与份额快照恢复，不让调用方指定新单位。
type SeatJob struct {
	Need      per.SeatNeed // 本次影响的业务日期
	Company   string       // 实际用工公司
	OrgID     int64        // 岗位所属门店
	Position  string       // 跨版本稳定岗位
	Share     string       // 核准份额凭据
	Occupancy string       // 来源占用凭据
}

// SeatOrder 只接受服务端已复核的整单，关联改动不二次争号。
type SeatOrder struct {
	units    map[int64]int32       // 锁内已核对原始凭据的编制单位
	Original perstore.SeatProof    // 只有切换前核准件可限定原始固定单位
	fixed    string                // 无新名册时按原单位参与同一分配算法
	Document SeatDocument          // 申请修订
	Jobs     []SeatJob             // 全部影响岗位
	Number   *NumberRequest        // 仅新入职和调入填写
	Carry    []perstore.SeatReturn // 已核实可沿用的具体旧行和版本
}

// SeatReservation 只在事务提交成功后使用，待退差额仍由生效事务处理。
type SeatReservation struct {
	Number NumberReservation // 号额或原号
	Seats  per.SeatDelta     // 新增、沿用及待释放
}

// Reserve 前置身份与人员锁由统一事务持有。任何一步失败必须把错误交给外层回滚。
func (q SeatOrder) Reserve(ctx context.Context, tx *ent.Tx) (SeatReservation, error) {
	if err := lockStaffTenant(ctx, tx, q.Document.TenantID); err != nil {
		return SeatReservation{}, err
	}
	// 岗位和额度按企业全量复核，不按操作人可见范围筛席。
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return SeatReservation{}, err
	}
	number, err := q.reserveNumber(ctx, tx)
	if err != nil {
		return SeatReservation{}, err
	}
	// 锁内重算后一次写入各段。
	delta, err := q.reserveSeats(ctx, tx, limits)
	if err != nil {
		return SeatReservation{}, err
	}
	return SeatReservation{Number: number, Seats: delta}, nil
}

// lock 核对同账套当前修订，旧页面不能把保留数挂到新单。
func (d SeatDocument) lock(ctx context.Context, tx *ent.Tx) (string, error) {
	c, err := tx.HcmCase.Query().Where(hcmcase.TenantID(d.TenantID), hcmcase.BookID(d.BookID),
		hcmcase.ID(d.CaseID), hcmcase.BusinessCode("PER")).ForUpdate().Only(ctx)
	if err != nil {
		return "", seatReadError(err)
	}
	// 主单和修订必须同时匹配。
	_, err = tx.HcmRevision.Query().Where(hcmrevision.TenantID(d.TenantID), hcmrevision.BookID(d.BookID),
		hcmrevision.CaseID(c.ID), hcmrevision.RevisionNo(c.CurrentNo), hcmrevision.ID(d.RevisionID)).ForUpdate().Only(ctx)
	return c.CompanyKey, seatReadError(err)
}

// seatReadError 隐去失效和越界单据的存在性。
func seatReadError(err error) error {
	if ent.IsNotFound(err) {
		return orgfacts.ErrConflict
	}
	return err
}

// sameNumber 不以同企业内另一份已经受理的号额抵扣本单。
func (d SeatDocument) sameNumber(n *NumberRequest) bool {
	return n != nil && n.Lookup.TenantID == d.TenantID && n.CaseID == d.CaseID && n.Revision == d.RevisionID
}

// reserveNumber 先锁原单，只有需要发号的入口才会进入现有的认领或预留路径。
func (q SeatOrder) reserveNumber(ctx context.Context, tx *ent.Tx) (NumberReservation, error) {
	company, err := q.Document.lock(ctx, tx)
	if err != nil || q.Number == nil {
		return NumberReservation{}, err
	}
	n := q.Number
	if !q.Document.sameNumber(n) || n.Kind == "ENTRY" && n.Lookup.Company != company {
		return NumberReservation{}, orgfacts.ErrConflict
	}
	// 调入单的目标公司由调入岗位确定。
	for _, j := range q.Jobs {
		if j.Company != n.Lookup.Company {
			return NumberReservation{}, orgfacts.ErrConflict
		}
	}
	return ReserveNumber(ctx, tx, *n)
}

// valid 归属与占用来源全部来自受控依据。
func (j SeatJob) valid() bool {
	return strings.TrimSpace(j.Company) != "" && strings.TrimSpace(j.Position) != "" &&
		strings.TrimSpace(j.Share) != "" && strings.TrimSpace(j.Occupancy) != "" && strings.TrimSpace(j.Need.Quota) != ""
}
