// 接收侧按已获权的支援行反查原段，隐藏原职不进入输出、筛选、计数或错误内容。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// loanReferences 仅为当前查询的可见支援保留最少键。
type loanReferences struct {
	parents map[int64]*ent.HcmPerSegment // 原派出段
	seats   map[int64][]*ent.HcmPerSeat  // 已核实或按历史实际期限释放
	proofs  map[int64]*ent.HcmPerBasis   // 接收侧的原始名额凭据
}

// verifyLoans 原段不可见时也必须核实依据，不从其他店补齐接收方的原单。
func (f *rosterFacts) verifyLoans() error {
	var parents, children []int64
	for _, r := range f.segments {
		if r.Kind != "SECONDMENT" || !f.visibleLoans[r.SegmentNo] {
			continue
		}
		// 必须有明确的派出段键。
		if r.ParentID == nil {
			return roles.ErrConflict
		}
		parents = append(parents, *r.ParentID)
		children = append(children, r.ID)
	}
	if len(parents) == 0 {
		return nil
	}
	return f.loadLoans(parents, children)
}

// loadLoans 父段和凭据一次加载，不在人员循环中查库。
func (f *rosterFacts) loadLoans(parents, children []int64) error {
	deps := loanReferences{map[int64]*ent.HcmPerSegment{}, map[int64][]*ent.HcmPerSeat{}, map[int64]*ent.HcmPerBasis{}}
	if err := deps.load(f, parents, children); err != nil {
		return err
	}
	return deps.verify(f)
}

// load 按企业加载，不通过接收店的查询授权扩展原职范围。
func (x loanReferences) load(f *rosterFacts, parents, children []int64) error {
	tenant := f.access.q.Tenant
	rows, err := f.Tx.HcmPerSegment.Query().Where(s.TenantID(tenant), s.IDIn(parents...), s.ReplacedByIsNil()).All(f.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		// 保留原段键，供已筛选子段引用。
		x.parents[r.ID] = r
	}
	if err = x.loadSeats(f, parents); err != nil {
		return err
	}
	return x.loadProofs(f, children)
}

// loadSeats 历史已释放的名额仍需按实际期间核对。
func (x loanReferences) loadSeats(f *rosterFacts, parents []int64) error {
	tenant := f.access.q.Tenant
	seats, err := f.Tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, u.TenantID(tenant), u.SegmentIDIn(parents...), u.SupersededByIsNil(), u.StateIn("USED", "RELEASED")).Order(ent.Asc(u.FieldValidFrom, u.FieldID)).All(f.ctx)
	if err != nil {
		return err
	}
	// 同一派出原段可以跨越多版额度。
	for _, r := range seats {
		if r.SegmentID == nil {
			return roles.ErrConflict
		}
		x.seats[*r.SegmentID] = append(x.seats[*r.SegmentID], r)
	}
	return nil
}

// loadProofs 仅从归档的接收批准行取得原额引用。
func (x loanReferences) loadProofs(f *rosterFacts, ids []int64) error {
	rows, err := f.Tx.HcmPerBasis.Query().Where(b.TenantID(f.access.q.Tenant), b.SegmentIDIn(ids...), b.Kind("QUOTA"), b.ReplacedByIsNil()).All(f.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if x.proofs[r.SegmentID] != nil {
			return roles.ErrConflict
		}
		x.proofs[r.SegmentID] = r
	}
	return nil
}

// verify 当前账号只获接收侧许可，原店身份永远不对外投影。
func (x loanReferences) verify(f *rosterFacts) error {
	for _, c := range f.segments {
		if !f.visibleLoans[c.SegmentNo] || c.ParentID == nil {
			continue
		}
		parent, seat := x.parents[*c.ParentID], x.seats[*c.ParentID]
		if !validParentSeat(c, parent, seat) {
			return roles.ErrConflict
		}
		// 快照资料还要与原事实和占用版本相符。
		if err := x.verifyProof(c, parent, f.jobs[c.EmploymentID]); err != nil {
			return err
		}
	}
	return nil
}

// validParentSeat 历史有效的占用可回查，不得超出真正的实占日界。
func validParentSeat(c, p *ent.HcmPerSegment, rows []*ent.HcmPerSeat) bool {
	return c != nil && p != nil && c.ValidUntil != nil && c.TenantID == p.TenantID && p.EmploymentID == c.EmploymentID &&
		!p.ValidFrom.After(c.ValidFrom) && (p.ValidUntil == nil || !p.ValidUntil.Before(*c.ValidUntil)) && coveredOriginal(p, rows)
}

// verifyProof 实际支援、批准资料和父段必须共同匹配。
func (x loanReferences) verifyProof(c, p *ent.HcmPerSegment, job *ent.HcmPerEmployment) error {
	b := x.proofs[c.ID]
	var proof perstore.TermProof
	if b == nil || b.RevisionID != c.RevisionID || b.ObjectKey != c.QuotaKey || json.Unmarshal(b.Facts, &proof) != nil {
		return roles.ErrConflict
	}
	if proof.Target == nil || proof.Target.Segment != c.SegmentNo || proof.Target.Occupancy != c.OccupancyKey || proof.ParentSegment != p.SegmentNo {
		return roles.ErrConflict
	}
	if job == nil || proof.Job != job.EmploymentNo {
		return roles.ErrConflict
	}
	// 内部只用同一雇佣的人员键，不读取个人明文。
	person := fmt.Sprint(job.PersonID)
	return perstore.CheckSecondmentParent(formalAssignment(c, job, person), formalAssignment(p, job, person), proof.ParentOccupancy)
}
