// 按本代确认决定批量回写最终期间、原职业依据和编制。
package directory

import (
	"crypto/sha256"
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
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
	if err := x.close.saveExitItems(log, x.uses); err != nil {
		return err
	}
	return x.followItems(log.cmd)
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

// followItems 缺日覆盖按事项待核，跨月同一来源只生成一个无日的待核项。
func (x *exitConfirmation) followItems(command int64) error {
	var rows []*ent.HcmPerFollowupCreate
	seen := map[string]bool{}
	for idx, item := range x.body.Term.Items {
		u := x.uses[idx]
		if seen[u.Key] || len(u.Existing) > 0 || item.State == "NOT_APPLICABLE" || item.State == "CONFIRMED" || item.State == "CHECKING" {
			continue
		}
		seen[u.Key] = true
		rows = append(rows, x.manualItem(u, item.State, item.Proof))
	}
	if len(rows) == 0 {
		return nil
	}
	// 同一事务批量固化登记时的实际经办人和逐项责任身份。
	saved, err := x.Tx.HcmPerFollowup.CreateBulk(rows...).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.registerExitOwners(command, saved)
}

// manualItem 按实际原单和核定责任人生成待核事项。
func (x *exitConfirmation) manualItem(u exitItemUse, status, proof string) *ent.HcmPerFollowupCreate {
	d := x.owners.docket

	state := "VERIFY"
	// HR 手工添加且未完成的事项允许责任人办结，系统来源缺结果仍为待核。
	if status == "MANUAL" || u.Source.Kind == "CUSTOM" && status == "PENDING" {
		state = "PENDING"
	}
	// 人工核查只能跟踪实际凭据，不代理确认原有下游投递。
	return x.Tx.HcmPerFollowup.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
		SetCompanyKey(d.CompanyKey).SetSubjectKey(d.SubjectKey).SetEmploymentID(x.job.ID).SetEpisodeKey(u.Source.Episode).SetOriginLineKey(u.Source.Origin).
		SetKind(u.Source.Kind).SetItemKey(u.Key).SetRouting("MANUAL").SetEdition(1).SetOwnerMember(u.Owner).SetProofRef(proof).SetStatus(state)
}

// registerExitOwners 直接沿用离职确认已锁定的团队，禁止按成员逐行查询。
func (x *exitConfirmation) registerExitOwners(command int64, items []*ent.HcmPerFollowup) error {
	proofs := make([]*ent.HcmPerEvidenceCreate, 0, len(items))
	for _, row := range items {
		m := x.team.Members[uint32(row.OwnerMember)]
		if m == nil || int64(m.MembershipID) != row.OwnerMember || m.BindingID <= 0 || m.Person == "" {
			return ErrConflict
		}
		owner := data.FollowupOwner{Member: row.OwnerMember, Binding: m.BindingID, Key: m.Person}
		proof, err := x.exitOwnerProof(command, row, owner)
		if err != nil {
			return err
		}
		proofs = append(proofs, proof)
	}
	return x.Tx.HcmPerEvidence.CreateBulk(proofs...).Exec(x.ctx)
}

// exitOwnerProof 以事项主键区分不同工作和版本，实际确认人与责任人分别留存。
func (x *exitConfirmation) exitOwnerProof(command int64, row *ent.HcmPerFollowup, owner data.FollowupOwner) (*ent.HcmPerEvidenceCreate, error) {
	raw, err := json.Marshal(map[string]any{"owner": owner, "item": row.ItemKey, "proof": row.ProofRef, "edition": row.Edition})
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("exit-owner-%d", row.ID)
	return x.Tx.HcmPerEvidence.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetCommandID(command).SetMemberID(int64(x.me.MembershipID)).SetBindingID(x.me.BindingID).SetActorKey(x.me.Person).
		SetEventKey(key).SetEdition(row.Edition).SetFollowupID(row.ID).SetProofKind("REGISTER").SetProofKey(key).
		SetBasis(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))), nil
}
