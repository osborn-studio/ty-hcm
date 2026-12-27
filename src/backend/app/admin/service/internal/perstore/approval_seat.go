// 入职申请的名额必须按当前企业、来源和预留段号核对受控批准件。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SeatProof 仅从受控记录解析，界面不允许提交名额单位和占量。
type SeatProof struct {
	legacy  bool   // 只由切换前有效原件标记，不能从快照反序列化。
	Book    string `json:"bookId"`        // 当前账套
	Company string `json:"company"`       // 实际雇主
	Store   string `json:"store"`         // 门店
	Source  string `json:"sourceKey"`     // 原始行
	Version string `json:"sourceVersion"` // 原始版本
	Segment string `json:"segmentNo"`     // 预留段号
	// 预留单位、份额和预占政策。
	Arrival string `json:"arrivalDate"` // 到岗日
	Quota   string `json:"quota"`       // 额度
	Unit    string `json:"unit"`        // 已批准的唯一单位
	Share   string `json:"share"`       // 份额
	Amount  string `json:"amount"`      // 预占数值
	Reserve *bool  `json:"reserve"`     // 是否在送审时预占
}

// ApprovedSeat 按业务日验证批准件，禁止未核准或缺失预占政策时默认扣减。
func (q Lookup) ApprovedSeat(ctx context.Context, db *ent.Client, key string) (SeatProof, error) {
	var s SeatProof
	row, err := q.policy(ctx, db, "APPROVAL", key)
	if err != nil {
		return s, err
	}
	return q.checkApprovedSeat(row)
}

// checkApprovedSeat 原件解析和来源比对在入职与补回时使用同一口径。
func (q Lookup) checkApprovedSeat(row *ent.HcmPerPolicy) (SeatProof, error) {
	var s SeatProof
	if decode(row.Spec, &s) != nil || s.Reserve == nil || s.Book != fmt.Sprint(q.Book) || s.Store != q.Store || s.Source != q.Key || s.Version != fmt.Sprint(q.Version) {
		return SeatProof{}, roles.ErrConflict
	}
	// 同一个占用凭据不可借给另一到岗日。
	if s.Arrival != q.Day.Format("2006-01-02") || !keys(s.Unit, s.Share, s.Quota, s.Company, s.Segment) {
		return SeatProof{}, roles.ErrConflict
	}
	// 核准的零份额仍计入实际关系，缺量和非法数值由统一精度规则拒绝。
	if _, err := per.Quantity(s.Amount); err != nil {
		return SeatProof{}, roles.ErrConflict
	}
	s.legacy = row.State == "LEGACY"
	return s, nil
}

// OriginalUnit 只有兼容阶段仍允许直接采用的原始批准件能提供固定单位。
func (s SeatProof) OriginalUnit() string {
	if s.legacy {
		return s.Unit
	}
	return ""
}
