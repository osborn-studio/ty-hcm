// 期初采用在原核对事务内把本次新增的实际主岗交给 0032。任何差异都必须回滚整个人组。
package data

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// openingSeatBatch 一个镜像内所有新增主岗须同时核准和预留，再由各自原段转实。
type openingSeatBatch struct {
	order    SeatOrder // 本账套原修订，不争号
	segments []int64   // 需转实的主岗，核准免占者除外
}

// BindOpeningSeats 只供已持人员锁、同笔完成 InspectOpening、独立核对和正式建档的采用事务调用。
func BindOpeningSeats(ctx context.Context, tx *ent.Tx, r perstore.ImportReceipt, d perstore.OpeningDecision) error {
	if tx == nil || d.Action != "APPLY" || d.Group < 1 || d.Group != r.Ref.Group || r.State != "ACCEPTED" || r.Ref.Tenant <= 0 || r.Ref.Attempt == "" {
		return orgfacts.ErrConflict
	}
	docs, err := openingDocuments(r)
	if err != nil {
		return err
	}
	return openingJobs(ctx, tx, docs, d.Plan)
}

// openingJobs 将同修订多家公司分配给同一整单，不能逐行争同一额度。
func openingJobs(ctx context.Context, tx *ent.Tx, docs map[string]SeatDocument, plan perstore.OpeningPlan) error {
	// 仅对新主岗转实，补缺不能重占既有工作。
	batches := map[SeatDocument]*openingSeatBatch{}
	for _, row := range plan.Create {
		doc := docs[row.Origin]
		if doc.BookID < 1 || doc.BookID != row.Area.Book {
			return orgfacts.ErrConflict
		}
		// 每个公司原号仅可消费一次，重复公司行不能拼成同一份实占。
		delete(docs, row.Origin)
		if batches[doc] == nil {
			batches[doc] = &openingSeatBatch{order: SeatOrder{Document: doc}}
		}
		if err := batches[doc].load(ctx, tx, row); err != nil {
			return err
		}
	}
	return occupyOpening(ctx, tx, batches, plan.Occupy)
}

// openingDocuments 按原号索引而非按批次账套分配各业务修订。
func openingDocuments(r perstore.ImportReceipt) (map[string]SeatDocument, error) {
	docs := map[string]SeatDocument{}
	for _, line := range r.Lines {
		v, m := line.Route, line.Mirror
		if line.Ref != r.Ref || v.Origin == "" || docs[v.Origin].RevisionID != 0 || m.Attempt != r.Ref.Attempt || m.Use != "REVIEW" {
			return nil, orgfacts.ErrConflict
		}
		// 命令、修订和实际行三方必须同账同单。
		if m.Revision < 1 || m.RevisionCase < 1 || m.RevisionBook != v.Book || m.CommandBook != v.Book || m.CommandCase != m.RevisionCase {
			return nil, orgfacts.ErrConflict
		}
		docs[v.Origin] = SeatDocument{TenantID: r.Ref.Tenant, BookID: v.Book, CaseID: m.RevisionCase, RevisionID: m.Revision}
	}
	return docs, nil
}

// load 在原修订上核实实际段，禁止用文件中手填的岗、份额或占用编号代替已建立的事实。
func (b *openingSeatBatch) load(ctx context.Context, tx *ent.Tx, row perstore.OpeningRow) error {
	d := b.order.Document
	seg, err := tx.HcmPerSegment.Query().Where(s.TenantID(d.TenantID), s.OriginBookID(d.BookID), s.RevisionID(d.RevisionID), s.SegmentNo(row.Job.Job),
		s.Kind("PRIMARY"), s.ReplacedByIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return seatReadError(err)
	}
	if !openingSegment(row, seg) {
		return orgfacts.ErrConflict
	}
	if err = b.owner(ctx, tx, row, seg.EmploymentID); err != nil {
		return err
	}
	// 免占也须核对原岗位与劳务资格，不能生成虚假单位。
	job := SeatJob{Need: row.Job, Company: row.Area.Company, OrgID: seg.OrgID, Position: seg.PositionKey, Share: seg.ShareKey, Occupancy: seg.OccupancyKey}
	b.order.Jobs = append(b.order.Jobs, job)
	if !seg.SeatExempt {
		b.segments = append(b.segments, seg.ID)
	}
	return nil
}

// openingSegment 起点必须是启用日，不能回溯到真实入职日预占。
func openingSegment(row perstore.OpeningRow, seg *ent.HcmPerSegment) bool {
	j := row.Job
	if j.Kind != "PRIMARY" || j.Period.From != row.Enabled || j.Period.Until != "" || j.Scope != (orgfacts.Period{}) || j.Period != seatDates(seg.ValidFrom, seg.ValidUntil) {
		return false
	}
	if j.Exempt != seg.SeatExempt || j.Exempt && (!j.Labor || seg.ExemptRef == nil || strconv.FormatInt(*seg.ExemptRef, 10) != j.Reason) {
		return false
	}
	return seg.QuotaKey == j.Quota && seg.Fte == j.FTE && strconv.FormatInt(seg.OrgID, 10) == row.Area.Store
}

// owner 任职段必须属于同次采用的本人、公司和新工作。
func (b *openingSeatBatch) owner(ctx context.Context, tx *ent.Tx, row perstore.OpeningRow, id int64) error {
	d := b.order.Document
	work, err := tx.HcmPerEmployment.Query().Where(e.TenantID(d.TenantID), e.ID(id), e.OriginBookID(d.BookID), e.RevisionID(d.RevisionID), e.EmployerKey(row.Area.Company)).Only(ctx)
	if err != nil {
		return seatReadError(err)
	}
	if seatDates(work.ValidFrom, work.ValidUntil) != row.Job.Period {
		return orgfacts.ErrConflict
	}
	// 使用已核实主体根，不按姓名、工号或手机号猜测。
	_, err = tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.ID(work.PersonID), p.PersonKey(row.Person), p.CanonicalIDIsNil(), p.State("ACTIVE")).Only(ctx)
	return seatReadError(err)
}

// occupyOpening 全部原件的重算结果须与锁内核准的每片一一对应。少片和额外占用都要撤销。
func occupyOpening(ctx context.Context, tx *ent.Tx, batches map[SeatDocument]*openingSeatBatch, want []per.SeatPart) error {
	remaining := map[per.SeatPart]bool{}
	for _, part := range want {
		if remaining[part] {
			return orgfacts.ErrConflict
		}
		remaining[part] = true
	}
	// 逐修订按固定次序争席，不能让映射遍历顺序改变先后。
	for _, d := range slices.SortedFunc(maps.Keys(batches), openingOrder) {
		if err := batches[d].occupy(ctx, tx, remaining); err != nil {
			return err
		}
	}
	if len(remaining) != 0 {
		return orgfacts.ErrConflict
	}
	return nil
}

// openingOrder 企业内始终先排序业务账套，再按同账套的修订主键排序。
func openingOrder(a, b SeatDocument) int {
	return cmp.Or(cmp.Compare(a.BookID, b.BookID), cmp.Compare(a.RevisionID, b.RevisionID))
}

// occupy 在同一笔事务使用正式席位入口，不允许复用旧片或释放已有单位。
func (b *openingSeatBatch) occupy(ctx context.Context, tx *ent.Tx, remaining map[per.SeatPart]bool) error {
	q, err := b.order.Reserve(ctx, tx)
	if err != nil {
		return err
	}
	if len(q.Seats.Keep)+len(q.Seats.Release) != 0 {
		return orgfacts.ErrConflict
	}
	for _, part := range q.Seats.Add {
		if !remaining[part] {
			return orgfacts.ErrConflict
		}
		delete(remaining, part)
	}
	// 仅在整单预留过关后使用原修订逐段转实。
	for _, id := range b.segments {
		if err = b.order.Document.BindSeats(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
