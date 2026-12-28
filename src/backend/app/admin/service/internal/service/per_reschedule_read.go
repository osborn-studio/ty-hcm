// 改期读侧只复用锁内核验现况并转换为既有改期判定输入。
package service

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// rescheduleVerification 资料版取 b36e 读取器，证件只保留结论与原依据日。
func rescheduleVerification(st directory.VerifyState, authority string) EntryVerification {
	owner := ReviewStamp{Member: st.Owner.Member, Binding: st.Owner.Binding, Epoch: st.Owner.Epoch,
		Actor: st.Owner.Actor, Principal: st.Owner.Principal, Authority: authority}
	v := EntryVerification{LoginUnavailable: st.LoginUnavailable, Stage: st.Stage, Mode: st.Mode, Start: st.Start,
		Version: st.Version, Owner: owner, Registration: st.Registration, Materials: st.Materials,
		DuplicateClear: st.DuplicateClear, Generations: st.Generations, Results: map[string]ItemResult{}}
	v.Answer = EntryAnswer{State: disputeState(st.Person), Disputed: st.Person.Disputed, Accepted: st.Person.Accepted}
	v.Expiry = rescheduleExpiry(st)
	for _, row := range st.Results {
		v.Results[row.Item] = rescheduleResult(row, authority)
	}
	return v
}

// rescheduleExpiry 已过期但说明通过与没有过期必须分开，缺失结论保持空值。
func rescheduleExpiry(st directory.VerifyState) ExpiryCheck {
	row := conclusionOf(st, "identity.expiry")
	// 旧识别行沿用统一字段键读取，不另查第二套数据源。
	if row.Item == "" {
		row = conclusionOf(st, string(per.IDExpiry))
	}
	if !row.Pass || st.Start == "" {
		return ExpiryCheck{}
	}
	// 只有明确的两种有效期结论才可参与改期判定。
	if row.Verdict == "CONFIRMED" {
		row.Verdict = row.PhotoState
	}
	switch row.Verdict {
	case "CURRENT", string(per.CurrentID):
		return ExpiryCheck{State: "CURRENT", Basis: st.Start}
	case "EXPIRED", string(per.ExpiredID):
		return ExpiryCheck{State: "EXPIRED", Basis: st.Start}
	default:
		return ExpiryCheck{}
	}
}

// rescheduleResult 逐项核看人、代次、证明和原始识别结论完整保留。
func rescheduleResult(row directory.VerifyConclusion, authority string) ItemResult {
	seen := ReviewStamp{Member: row.Member, Binding: row.Binding, Epoch: row.Epoch, Actor: row.Actor,
		Principal: row.Principal, Authority: authority}
	check := ItemCheck{Field: row.Item, Generation: row.Generation, SeenBy: seen, Proof: row.Proof,
		At: row.At, Recognition: row.Verdict, Verified: true, Pass: row.Pass}
	return ItemResult{ItemCheck: check, Manual: row.State != ""}
}

// proposeReschedule 将锁内装配交给既有 ArrivalChange，不另写一套改期规则。
func proposeReschedule(w *directory.RescheduleWork, day string) ArrivalDateResult {
	if w == nil || w.Root == nil {
		return ArrivalDateResult{Action: "DENY"}
	}
	v, grant := rescheduleCase(w)
	dates := ArrivalDates{Key: v.Key, Expected: v.Version, Day: day, Known: true,
		Locks: rescheduleLocks(w.Locks), Vacancy: rescheduleVacancy(w.Vacancy)}
	change := ArrivalChange{Dates: dates, Employment: w.Employment, ProbationEnd: w.ProbationEnd, NoProbation: w.NoProbation}
	// 服务端已按新日期与当前照片版本找到有效结论才交给判定层。
	if w.Recheck != nil {
		change.Expiry = rescheduleRecheck(w, v, grant)
	}
	return change.Propose(v, grant)
}

// rescheduleRecheck 重核凭据沿用实际核验人身份，不要求改期提交人自己看原件。
func rescheduleRecheck(w *directory.RescheduleWork, v ArrivalCase, g ArrivalGrant) *ArrivalExpiry {
	b := w.Recheck.Basis
	stamp := ReviewStamp{Member: b.Member, Binding: b.Binding, Epoch: b.Epoch, Actor: b.Actor, Authority: w.Recheck.Digest}
	return &ArrivalExpiry{Key: v.Key, Version: v.Review.Version, Day: b.Day, Conclusion: b.Conclusion,
		Grant: ArrivalGrant{Scope: v.Key.Scope, Role: "HR",
			Actor: ReviewActor{Member: b.Member, Binding: b.Binding, Epoch: b.Epoch, Actor: b.Actor, Authority: w.Recheck.Digest, Handle: true, Original: true}},
		Check: ItemCheck{Field: "identity.expiry", Generation: v.Review.generation("identity.expiry") + 1, SeenBy: stamp,
			Proof: b.ViewProof, At: w.Recheck.At, Recognition: "MANUAL", Pass: true, Verified: true,
			Explanation: "已核对证件原件并重核新日期"}}
}

// rescheduleCase 原执行、指令代与当前已批修订构成唯一改期基准。
func rescheduleCase(w *directory.RescheduleWork) (ArrivalCase, ArrivalGrant) {
	r, doc := w.Root, w.Root.Doc
	// 改期基准只取原批准修订、原执行和当前未封指令代。
	scope := ArrivalScope{Tenant: doc.TenantID, Book: doc.BookID, Company: doc.CompanyKey, Store: doc.OrgID}
	key := ArrivalKey{Scope: scope, Case: doc.CaseID, Revision: r.Rev.ID, Execution: r.Exec.ID,
		Generation: r.Instr.Generation, Day: r.Instr.EffectiveDay.Format(time.DateOnly)}
	actor := ReviewActor{Member: int64(w.Actor.MemberID), Binding: w.Actor.BindingID, Epoch: w.Epoch, Actor: w.Actor.PersonKey,
		Authority: w.Authority, Handle: w.Handle, Arrival: w.Arrival, Original: w.Original}
	grant := ArrivalGrant{Scope: scope, Actor: actor, Role: w.Role}
	// 资料版读取器只提供原证件结论，当前新日另有有效重核时补齐日期。
	review := rescheduleVerification(w.State, w.Authority)
	if w.Recheck != nil {
		review.Expiry.Day = w.Recheck.Basis.Day
	}
	v := ArrivalCase{Key: key, Version: doc.Version, Zone: w.Zone, Now: w.Now, Subject: doc.SubjectKey,
		Aliases: w.Aliases, Approved: true, Execution: r.Exec.State, Change: r.DateState(), Review: review,
		NumberWaiting: w.NumberWaiting, NumberExhausted: w.NumberExhausted, Fact: ArrivalFact{State: "ABSENT"}}
	v.Review.Stage = rescheduleStage(doc.Stage)
	v.loadDateVisit(w, grant)
	return v, grant
}

// rescheduleStage 已结束或已落实的日期进度回到待到岗，在审和待落实保持原阶段。
func rescheduleStage(stage string) string {
	switch stage {
	case data.DateApproved, "DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return "ARRIVAL"
	}
	return stage
}

// rescheduleVacancy 只读闭包已经绑定当前锁内原单，不接受页面指定其他指令。
func rescheduleVacancy(check func(orgfacts.Period) ([]string, bool)) ArrivalVacancy {
	if check == nil {
		return nil
	}
	return func(_ ArrivalKey, p orgfacts.Period) ([]string, bool) { return check(p) }
}

// rescheduleLocks 锁期左闭右开，service 的含末日由止日减一天得到。
func rescheduleLocks(rows []*ent.HcmPerPeriodLock) []ArrivalLock {
	out := make([]ArrivalLock, 0, len(rows))
	for _, row := range rows {
		out = append(out, rescheduleLock(row))
	}
	return out
}

// rescheduleLock policy_id 是双人核准依据，缺 policy_id 保持零并由判定层拒绝。
func rescheduleLock(row *ent.HcmPerPeriodLock) ArrivalLock {
	lock := ArrivalLock{Tenant: row.TenantID, Book: row.BookID, Company: row.CompanyKey, Business: row.BusinessCode,
		First: row.ValidFrom.Format(time.DateOnly), ID: row.ID, Edition: row.Version, Proof: row.PolicyID, State: "ACTIVE"}
	if row.ValidUntil != nil {
		lock.Last = row.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if !row.ActivatedAt.IsZero() {
		lock.Effective = row.ActivatedAt
	}
	return lock
}

// loadDateVisit 实到与亲验分别从原单读取，只有同一次现场签署可以提出实到日。
func (v *ArrivalCase) loadDateVisit(w *directory.RescheduleWork, g ArrivalGrant) {
	v.Review.ArrivalIssue = w.Issue
	r, p := w.Fact, w.Inspection
	if r == nil {
		return
	}
	v.Fact.State = r.Kind
	if r.ActualDay == nil {
		return
	}
	source, err := arrivalSource(r.ProofRef, r.ID)
	if err != nil {
		return
	}
	v.Fact = ArrivalFact{ID: r.ID, Edition: r.FactNo, State: r.Kind, Episode: r.EpisodeKey, Source: source, Actual: r.ActualDay.Format(time.DateOnly), ReportedAt: r.CreatedAt}
	// 亲验事实仅由已见本人、已核对原件且对得上的入口签发。
	if p == nil || p.InspectedAt == nil || p.ActualDay == nil || p.PriorID == nil || p.EpisodeKey != r.EpisodeKey || p.PrincipalKey != nil || p.ProofRef == "" {
		return
	}
	by := ReviewStamp{Actor: p.ActorKey, Member: p.MemberID, Binding: p.BindingID, Epoch: g.Actor.Epoch, Authority: w.Authority}
	v.Inspection = ArrivalInspection{ID: p.ID, Key: v.Key, Fact: *p.PriorID, Edition: r.FactNo, Actual: p.ActualDay.Format(time.DateOnly), By: by,
		At: *p.InspectedAt, Person: true, Original: true, Match: true, Current: p.FactNo > r.FactNo}
}
