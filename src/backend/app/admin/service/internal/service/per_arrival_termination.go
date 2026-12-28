// 正式执行命令锁内还原原件。终止只处理未生效事实，不签发新的到岗或未到记录。
package service

import (
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
)

// decideEntryStop 关闭及余额处理仍由同一执行命令完成，服务层只作业务判断。
func decideEntryStop(q directory.EntryStop) bool {
	p, c := q.Review, q.Closing
	if c.Block == nil || !p.Verified || !p.Request.Permanent || c.Parties.Unresolved {
		return false
	}
	v, err := stopVisit(q)
	if err != nil {
		return false
	}
	current := stopBasis(q, v.Key)
	frozen := current
	frozen.Block, frozen.Digest = c.Block.ID, c.Block.Digest
	// 身份授权、签署摘要和独立回避均以当前原单为准。
	a := EntryClosure{Case: v, Current: current, Frozen: frozen, Granted: p.Request.Authorized, AuthorityChecked: p.Current == p.Signed,
		Participants: p.Excluded, Reason: p.Request.Reason, Evidence: c.Block.ID, Unique: p.Unapplied, SeatHeld: q.Facts.Seat, NumberHeld: q.Facts.Number}
	a.stopConditions(q)
	plan := a.Decide()
	return plan.Action == "TERMINATE" && plan.FollowAttendance == (q.Facts.Report != nil) && plan.ReturnNumber == q.Facts.Number && plan.ReturnSeat == q.Facts.Seat
}

// stopBasis 预览签署绑定执行版本、实际处置人和原指令，受阻依据另用留存原件比对。
func stopBasis(q directory.EntryStop, k ArrivalKey) ClosureBasis {
	b := q.Review.Current
	actor := ReviewStamp{Member: int64(b.Actor.MemberID), Binding: b.Actor.BindingID, Epoch: q.Epoch, Actor: b.Actor.PersonKey, Principal: b.PrincipalKey, Authority: q.Authority}
	return ClosureBasis{Key: k, Version: q.Review.Request.ExpectedVersion, Block: b.BlockID, Digest: q.Closing.Basis, Operator: actor}
}

// stopVisit 只有独立处置核实了本单历次记录且无任何到店线索才可签署确未到。
func stopVisit(q directory.EntryStop) (ArrivalCase, error) {
	r, d, i := q.Record.Row, q.Record.Docket, q.Record.Instruction
	scope := ArrivalScope{Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID}
	key := ArrivalKey{Scope: scope, Case: d.CaseID, Revision: d.RevisionID, Execution: r.ID, Generation: i.Generation, Day: i.EffectiveDay.Format(time.DateOnly)}
	v := ArrivalCase{Key: key, Version: r.Version, Zone: q.Zone, Now: q.Record.At, Subject: d.SubjectKey, Aliases: q.Closing.Periods.Aliases,
		Execution: r.State, Change: "NONE", NumberExhausted: q.Facts.Exhausted}
	report := q.Facts.Report
	if report == nil {
		v.Fact.State = "ABSENT"
		return v, nil
	}
	// 到岗日取实际报到，补报时间和亲验时刻不替换真实日期。
	source, err := arrivalSource(report.ProofRef, report.ID)
	if err != nil {
		return v, err
	}
	v.Fact = ArrivalFact{ID: report.ID, Edition: report.FactNo, State: report.Kind, Episode: report.EpisodeKey, Source: source, Actual: report.ActualDay.Format(time.DateOnly), ReportedAt: report.CreatedAt}
	v.stopInspection(q)
	return v, nil
}

// stopInspection 有亲验即包含原签署者及委托方，不能把审批人误作实际查验人。
func (v *ArrivalCase) stopInspection(q directory.EntryStop) {
	if row := q.Facts.Inspection; row != nil {
		by := ReviewStamp{Actor: row.ActorKey, Member: row.MemberID, Binding: row.BindingID}
		if row.PrincipalKey != nil {
			by.Principal = *row.PrincipalKey
		}
		v.Inspection = ArrivalInspection{ID: row.ID, Key: v.Key, Fact: *row.PriorID, Edition: v.Fact.Edition, Actual: row.ActualDay.Format(time.DateOnly), At: *row.InspectedAt, By: by}
	}
}

// stopConditions 历次投递已由原执行逐次查证。未结事项仅作为跟进依据，不销账。
func (c *EntryClosure) stopConditions(q directory.EntryStop) {
	r, p := q.Record.Row, q.Review
	if r.AttemptNo == 0 {
		c.Attempts, c.Sealed = "NEVER_SENT", p.ClosedThrough == 0
	} else {
		c.Attempts, c.Sealed = p.Result.Outcome, p.Result.Sealed && p.Result.AttemptNo == r.AttemptNo && p.ClosedThrough == r.AttemptNo
	}
	c.ApprovedError = q.Facts.Correction != nil
	c.PermanentLoss = q.Closing.Cause == "PER_IDENTITY_LOST"
	c.ExhaustionFinal = q.Facts.Exhausted
	if len(q.Closing.Periods.Locks) > 0 {
		c.Lock = LockClosure{Active: true, ApprovedByTwo: len(q.Closing.Periods.Policies) > 0, Overlaps: true, Final: q.Facts.LockFinal}
	}
	// 出勤核实须有当日实际跟进和登记凭据。
	if v, f := q.Facts.Followup, q.Facts.Proof; v != nil && f != nil {
		c.AttendanceChecked = v.OwnerMember > 0 && v.ProofRef != "" && f.Digest != "" && f.CommandID > 0
		c.Handoff = v.ID
	}
}
