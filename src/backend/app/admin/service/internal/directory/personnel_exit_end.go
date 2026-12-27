// 按本代确认决定批量回写最终期间、原职业依据和编制。
package directory

import (
	"entgo.io/ent/dialect/sql"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// endWork 交接失败也不能留下已确认或部分释放的工作。
func (x *exitConfirmation) endWork(log *changeBatch) error {
	if err := x.endSegments(log); err != nil {
		return err
	}
	if err := x.endSeats(log); err != nil {
		return err
	}
	if err := x.close.endJob(log); err != nil {
		return err
	}
	// 更正不产生新的交接原件，本次只记实际变化。
	if x.body.ExitItemsFrom != 0 {
		return x.reconfirm(log)
	}
	// 冻结的月件按原顺序和原单发依据落库。
	if err := x.close.saveHandoffs(log); err != nil {
		return err
	}
	return x.followItems()
}

// endSegments 只缩短确认计划列出的段，相邻已结束的段不再更新。
func (x *exitConfirmation) endSegments(log *changeBatch) error {
	ids := make([]int64, 0, len(x.ends))
	touched := map[int64]bool{}
	for _, r := range x.work.Segments {
		if _, ok := x.ends[r.SegmentNo]; ok {
			ids = append(ids, r.ID)
			touched[r.ID] = true
			log.closeRow("SEGMENT", r.ID, r.Version)
		}
	}
	if len(ids) != len(x.ends) {
		return ErrConflict
	}
	// 原有自然止日更早时不延长。
	day := x.close.q.Day
	n, err := x.Tx.HcmPerSegment.Update().Where(s.TenantID(x.job.TenantID), s.IDIn(ids...), s.ReplacedByIsNil(), s.ValidFromLT(day),
		s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(day))).SetValidUntil(day).SetUpdatedAt(x.Now).AddVersion(1).Save(x.ctx)
	if err = exitCount(n, ids, err); err != nil {
		return err
	}
	return x.endBasis(log, touched)
}

// endBasis 历史版本不变，仍生效的任职依据与实际段同时结束。
func (x *exitConfirmation) endBasis(log *changeBatch, touched map[int64]bool) error {
	var ids []int64
	day := x.close.q.Day
	for _, r := range x.work.Basis {
		if r.ReplacedBy != nil || !touched[r.SegmentID] || r.ValidUntil != nil && !r.ValidUntil.After(day) {
			continue
		}
		if !r.ValidFrom.Before(day) {
			return ErrConflict
		}
		ids = append(ids, r.ID)
		log.closeRow("BASIS", r.ID, 1)
	}
	n, err := x.Tx.HcmPerBasis.Update().Where(b.TenantID(x.job.TenantID), b.IDIn(ids...), b.ReplacedByIsNil()).SetValidUntil(day).Save(x.ctx)
	return exitCount(n, ids, err)
}

// endSeats 横跨截止的才缩短。截止后才开始的实占在原起日退回，保留空片凭据。
func (x *exitConfirmation) endSeats(log *changeBatch) error {
	var whole, part []int64
	day := x.close.q.Day
	for _, r := range x.work.Seats {
		// 刚好在首个不在册日到期的实占不收短，但仍须登记一次实际释放。
		_, shorten := x.release[r.SegmentNo]
		if r.State != "USED" || !shorten && (r.ValidUntil == nil || !r.ValidUntil.Equal(day)) || r.ValidUntil != nil && r.ValidUntil.Before(day) {
			continue
		}
		if r.ValidFrom.Before(day) {
			part = append(part, r.ID)
		} else {
			whole = append(whole, r.ID)
		}
		log.closeRow("SEAT", r.ID, r.Version)
	}
	// 分成两次批量更新，不重复处理已提前退额的片段。
	if err := x.releaseSeats(part, &day); err != nil {
		return err
	}
	return x.releaseSeats(whole, nil)
}

// releaseSeats 释放依据和实际确认时刻与追溯失效日分开保存。
func (x *exitConfirmation) releaseSeats(ids []int64, day *time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	change := x.Tx.HcmPerSeat.Update().Where(u.TenantID(x.job.TenantID), u.IDIn(ids...), u.State("USED"), u.SupersededByIsNil()).
		SetNillableValidUntil(day).SetReleaseRef(x.revisionRef()).SetState("RELEASED").SetReleasedAt(x.Now).SetUpdatedAt(x.Now).AddVersion(1)
	if day == nil {
		change.Modify(func(q *sql.UpdateBuilder) { q.Set(u.FieldValidUntil, sql.Expr(u.FieldValidFrom)) })
	}
	n, err := change.Save(x.ctx)
	return exitCount(n, ids, err)
}

// followItems 原件仅有月份时挂逐项人工核实，不能由月份推造逐日收款或下游回执。
func (x *exitConfirmation) followItems() error {
	var rows []*ent.HcmPerFollowupCreate
	for _, item := range x.body.Term.Items {
		if item.State == "NOT_APPLICABLE" || item.State == "CONFIRMED" {
			continue
		}
		row, err := x.followItem(item)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	// 全部已查清时保留原清单，不重复建跟进。
	if len(rows) == 0 {
		return nil
	}
	return x.Tx.HcmPerFollowup.CreateBulk(rows...).Exec(x.ctx)
}

// followItem 以工作、类别、真实项目和月份去重。原责任队列保留在交接，当前确认人负责逐项核实。
func (x *exitConfirmation) followItem(i perstore.ExitItem) (*ent.HcmPerFollowupCreate, error) {
	d := x.owners.docket
	episode := fmt.Sprintf("WORK.%d", x.job.ID)
	if x.job.EpisodeKey != nil {
		episode = *x.job.EpisodeKey
	}
	origin := orgDigest(i.Kind, i.Item, i.Period)
	source := perstore.FollowupSource{TenantID: d.TenantID, Episode: episode, Kind: i.Kind, Origin: origin}
	key, err := source.ItemKey()
	if err != nil {
		return nil, err
	}
	// 暂缺日覆盖的月件只核原清单，不混入已确认单发。
	return x.Tx.HcmPerFollowup.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
		SetCompanyKey(d.CompanyKey).SetSubjectKey(d.SubjectKey).SetEmploymentID(x.job.ID).SetEpisodeKey(episode).SetOriginLineKey(origin).
		SetKind(i.Kind).SetItemKey(key).SetRouting("MANUAL").SetEdition(1).SetOwnerMember(int64(x.me.MembershipID)).SetProofRef(i.Proof).SetStatus("PENDING"), nil
}
