// 按原工作读取相交的主岗和全部兼岗，受控原因、名额与任职同时冻结。
package directory

import (
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// positions 不按今天或经办人可见范围过滤，逐岗核实原实占及原免占。
func (w *relationWork) positions() error {
	q := w.Tx.HcmPerSegment.Query().Where(s.TenantID(w.q.Tenant), s.EmploymentID(w.job.ID), s.ReplacedByIsNil(), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(w.q.Day)))
	if end := w.previous.ValidUntil; end != nil {
		q.Where(s.ValidFromLT(*end))
	}
	rows, err := q.Order(ent.Asc(s.FieldID)).ForUpdate().All(w.ctx)
	if err != nil {
		return err
	}
	facts, err := w.postFacts(rows)
	if err != nil {
		return err
	}
	// 同一工作在生效日恰有一个主岗，跟随后续发生的主岗也不能漏查。
	if w.segment == nil || fmt.Sprint(w.segment.OrgID) != w.proof.Store {
		return roles.ErrForbidden
	}
	if err = w.authority(); err != nil {
		return err
	}
	return w.preparePosts(facts)
}

// preparePosts 先核本次选择，再逐岗复核原有占用和受控原因。
func (w *relationWork) preparePosts(facts []*transferPart) error {
	if err := w.selectExemptions(facts); err != nil {
		return err
	}
	return w.collectPosts(facts)
}

// postFacts 统一装入审批依据及实占，重叠的支援依冲突矩阵先行结束。
func (w *relationWork) postFacts(rows []*ent.HcmPerSegment) ([]*transferPart, error) {
	var ids []int64
	var facts []*transferPart
	byID := map[int64]*transferPart{}
	for _, r := range rows {
		if r.Kind == "SECONDMENT" || r.OriginBookID != w.q.Book {
			return nil, roles.ErrConflict
		}
		if r.Kind == "PRIMARY" && !r.ValidFrom.After(w.q.Day) {
			w.segment = r
		}
		byID[r.ID] = &transferPart{Post: r}
		ids = append(ids, r.ID)
		facts = append(facts, byID[r.ID])
	}
	// 读取已释放历史片时仍按真实有效日期核算。
	x := &transferChange{termChange: w.termChange}
	if err := x.partFacts(ids, byID); err != nil {
		return nil, err
	}
	return facts, nil
}

// collectPosts 原段、凭证、实际席位及受控原因任何一项变化都须重新核准。
func (w *relationWork) collectPosts(facts []*transferPart) error {
	var refs []int64
	var ranges []relationRange
	for _, p := range facts {
		if err := w.addPost(p); err != nil {
			return err
		}
		if p.Post.SeatExempt {
			refs = append(refs, *p.Post.ExemptRef)
		}
		ranges = append(ranges, w.jobRange(p.Post))
	}
	// 审批不能因原岗位变化而静默缩小授权清单。
	if w.row == nil {
		w.body.RelationRanges = ranges
	} else if !slices.Equal(w.body.RelationRanges, ranges) {
		return roles.ErrConflict
	}
	w.digest = orgDigest(w.digest, facts, ranges)
	return w.exemptReasons(refs)
}

// exemptReasons 无免占时不读取受控原件。
func (w *relationWork) exemptReasons(refs []int64) error {
	if e := w.body.RelationExempt; e != nil {
		refs = append([]int64{e.Ref}, refs...)
	}
	if len(refs) == 0 {
		return nil
	}
	proofs, err := perstore.ExemptionReasons(w.ctx, w.Tx, w.job, refs)
	if err != nil {
		return err
	}
	w.digest = orgDigest(w.digest, proofs)
	return nil
}

// addPost 按原免占证据和已有占用分开处理，不能为无据的缺口事后补单。
func (w *relationWork) addPost(p *transferPart) error {
	r := p.Post
	n := per.SeatNeed{Job: r.SegmentNo, Kind: r.Kind, Quota: r.QuotaKey, Period: rosterSpan(r.ValidFrom, r.ValidUntil), FTE: r.Fte}
	if err := w.originalNeed(p, &n); err != nil {
		return err
	}
	// 预占关联一个稳定的真实段或本申请预留的新段，不能仅按份额匹配。
	w.needs = append(w.needs, n)
	w.posts = append(w.posts, p)
	n.Period = w.jobRange(r).Period
	n.Labor = w.proof.Value == "LABOR"
	n.Reason, n.Exempt = w.exemptions[r.SegmentNo]
	w.order.Jobs = append(w.order.Jobs, data.SeatJob{Need: n, Company: w.job.EmployerKey, OrgID: r.OrgID, Position: r.PositionKey, Share: r.ShareKey, Occupancy: r.OccupancyKey})
	return nil
}

// originalNeed 区分原本实占和核准的免占原件。不能将劳务免占跨过下一次实际类型变化。
func (w *relationWork) originalNeed(p *transferPart, n *per.SeatNeed) error {
	r := p.Post
	if !r.SeatExempt {
		return w.carryPost(p)
	}
	if until := w.previous.ValidUntil; until != nil && (r.ValidUntil == nil || r.ValidUntil.After(*until)) {
		return roles.ErrConflict
	}
	if w.previous.ValueKey != "LABOR" || len(p.Seats) != 0 || !perstore.ExemptBasis(r, p.Basis) {
		return roles.ErrConflict
	}
	// 变更日前已生效的任职保留其原段，另给接续段安排稳定号码。
	n.Labor, n.Exempt, n.Reason = true, true, fmt.Sprint(*r.ExemptRef)
	if r.ValidFrom.Before(w.q.Day) && w.exemptRef(r) == nil {
		n.Job = w.continuation(r)
	}
	return nil
}

// carryPost 只带本次交集覆盖的已核实原行，工作其他日期不参与退额。
func (w *relationWork) carryPost(p *transferPart) error {
	if !coveredOriginal(p.Post, p.Seats) {
		return roles.ErrConflict
	}
	for _, r := range p.Seats {
		if r.ValidUntil != nil && !w.q.Day.Before(*r.ValidUntil) || w.previous.ValidUntil != nil && !r.ValidFrom.Before(*w.previous.ValidUntil) {
			continue
		}
		w.order.Carry = append(w.order.Carry, perstore.SeatReturn{ID: r.ID, Version: r.Version})
	}
	return nil
}
