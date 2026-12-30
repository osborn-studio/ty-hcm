// 结束资格从原修订、执行封代及实际报到核实。已关联重试不再改变任何使用期限。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// closed 未送审的取消稿无执行，批准件须能回查本次关闭命令和已封代的最后指令。
func (r *reissueRepo) closed(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	d := r.work.Doc
	rev, err := tx.HcmRevision.Get(ctx, d.RevisionID)
	if err != nil {
		return err
	}
	if err = r.noChanges(ctx, tx); err != nil {
		return err
	}
	// 未送审稿不应存在生效指令。
	exec, err := tx.HcmExecution.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID)).Only(ctx)
	if ent.IsNotFound(err) && rev.ApprovalState == "DRAFT" && d.Stage == "CANCELLED" {
		return r.arrival(ctx, tx, f, nil)
	}
	if err != nil {
		return err
	}
	if rev.ApprovalState != "APPROVED" || exec.State != "TERMINATED" || exec.TerminateCommandID == nil {
		return roles.ErrConflict
	}
	return r.sealed(ctx, tx, f, exec)
}

// sealed 只认本次关闭的最后一代，旧代或仍在途的指令均不满足条件。
func (r *reissueRepo) sealed(ctx context.Context, tx *ent.Tx, f *ReissueScope, exec *ent.HcmExecution) error {
	d := r.work.Doc
	s, err := tx.HcmPerInstruction.Query().Where(i.TenantID(d.TenantID), i.BookID(d.BookID), i.ExecutionID(exec.ID)).Order(ent.Desc(i.FieldGeneration)).First(ctx)
	if err != nil {
		return err
	}
	if s.SealedAt == nil {
		return roles.ErrConflict
	}
	f.Source.Key.Execution, f.Source.Key.Generation = exec.ID, s.Generation
	f.Source.Approved, f.Source.Execution = true, exec.State
	return r.decision(ctx, tx, f, *exec.TerminateCommandID)
}

// decision 别的代次、失效或未完成处置不能据以重开。
func (r *reissueRepo) decision(ctx context.Context, tx *ent.Tx, f *ReissueScope, cmd int64) error {
	k := f.Source.Key
	row, err := tx.HcmPerDecision.Query().Where(b.TenantID(k.Scope.Tenant), b.BookID(k.Scope.Book), b.RevisionID(k.Revision), b.ExecutionID(k.Execution),
		b.CommandID(cmd), b.State("COMPLETED"), b.KindIn("NO_SHOW", "TERMINATE"), b.InstructionGeneration(k.Generation)).Only(ctx)
	if err != nil {
		return err
	}
	if row.Kind == "NO_SHOW" && r.work.Doc.Stage != "CANCELLED" {
		return roles.ErrConflict
	}
	if row.Kind == "TERMINATE" {
		r.termination = cmd
	}
	return r.arrival(ctx, tx, f, row)
}

// arrival 真实未到不含实际日，同一天有异议或仍需核实时不得按未到处理。
func (r *reissueRepo) arrival(ctx context.Context, tx *ent.Tx, f *ReissueScope, decision *ent.HcmPerDecision) error {
	d := r.work.Doc
	rows, err := tx.HcmPerArrival.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID)).Order(ent.Asc(a.FieldFactNo), ent.Asc(a.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	// 只有未送审取消及无报到终止允许没有报到记录。
	if len(rows) == 0 && (decision == nil || decision.Kind == "TERMINATE") {
		f.Source.Fact.State = "ABSENT"
		return nil
	}
	if decision == nil || len(rows) == 0 {
		return roles.ErrConflict
	}
	if decision.Kind != "NO_SHOW" {
		return r.actual(f, rows)
	}
	return r.absence(f, decision, rows)
}

// absence 真实未到只认同一处置、同一修订的唯一事实。
func (r *reissueRepo) absence(f *ReissueScope, decision *ent.HcmPerDecision, rows []*ent.HcmPerArrival) error {
	var row *ent.HcmPerArrival
	pending := make(map[int64]*ent.HcmPerArrival)
	for _, fact := range rows {
		if fact.RevisionID != r.work.Doc.RevisionID || fact.ActualDay != nil {
			return roles.ErrConflict
		}
		// 只允许与本次关闭命令相符的唯一未到，其余历史必须逐一核清。
		if fact.Kind == "NO_SHOW" && row == nil && fact.CommandID == decision.CommandID {
			row = fact
		} else if !trackDismissed(pending, fact) {
			return roles.ErrConflict
		}
	}
	if row == nil || len(pending) != 0 {
		return roles.ErrConflict
	}
	f.Source.Fact = ArrivalFact{ID: row.ID, Edition: row.FactNo, State: "ABSENT", ReportedAt: row.CreatedAt}
	return nil
}

// trackDismissed 按事实序号回放，只有同一事件紧接原事实的失效结论才能解除阻碍。
func trackDismissed(pending map[int64]*ent.HcmPerArrival, row *ent.HcmPerArrival) bool {
	switch row.Kind {
	case "MESSAGE", "OBJECTION", "MISMATCH":
		pending[row.ID] = row
		return true
	case "INVALID":
		if row.PriorID == nil {
			return false
		}
		origin := pending[*row.PriorID]
		// 不能跨报到事件抵消异议，也不接受孤立或重复结论。
		if origin == nil || origin.EpisodeKey != row.EpisodeKey || origin.FactNo+1 != row.FactNo {
			return false
		}
		delete(pending, origin.ID)
		return true
	}
	return false
}

// actual 无法判清本次报到、已核日期和交接时拒绝重新发单。
func (r *reissueRepo) actual(f *ReissueScope, rows []*ent.HcmPerArrival) error {
	if err := r.visit.ReadVisits(rows, r.work.Doc.RevisionID); err != nil {
		return roles.ErrConflict
	}
	// 仅有核清的异议时无实到日，沿用终止单的原安排重填。
	first := r.visit.Report
	if first == nil {
		f.Source.Fact.State = "ABSENT"
		return nil
	}
	// 核查首次报到来源，后继亲验不能代替实际凭据。
	src, err := arrivalSource(first.ProofRef, first.ID)
	if err != nil {
		return roles.ErrConflict
	}
	f.Source.Fact = ArrivalFact{ID: first.ID, Edition: first.FactNo, State: "REPORT", Source: src, Episode: first.EpisodeKey, Actual: first.ActualDay.Format(time.DateOnly), ReportedAt: first.CreatedAt}
	return nil
}

// employment 按当前企业全部工作和别名核实，原单已有生效或本公司仍有工作不能另开入职。
func (r *reissueRepo) employment(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	d := r.work.Doc
	used, err := tx.HcmPerEmployment.Query().Where(j.TenantID(d.TenantID), j.RevisionID(d.RevisionID)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	// 同企业还须排除本人及别名归属下的在职冲突。
	if err = r.shared(ctx, tx, f); err != nil {
		return err
	}
	f.NoEmployment = true
	if f.Source.noVisit() {
		return nil
	}
	return r.settlement(ctx, tx, f)
}

// shared 本人在别家公司仍有工作时，只采用当前合法共用值。
func (r *reissueRepo) shared(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	d := r.work.Doc
	root, err := r.materials.ProfileRoot(ctx, tx, d)
	if err != nil {
		return err
	}
	if root != 0 {
		works, err := data.LockProfileWorks(ctx, tx, data.ProfileWorkQuery{Tenant: d.TenantID, Person: root, At: r.work.Now})
		if err != nil {
			return err
		}
		// 跨公司仅授权读取当前共用字段。
		for _, job := range works {
			if job.Company == d.CompanyKey {
				return roles.ErrConflict
			}
		}
		f.Shared = len(works) > 0
	}
	return nil
}

// settlement 仅接受已核报到的实际日和原结算范围，已结事项不对新单投递。
func (r *reissueRepo) settlement(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	d, v := r.work.Doc, f.Source.Fact
	day, err := time.Parse(time.DateOnly, v.Actual)
	if err != nil {
		return roles.ErrConflict
	}
	// 与正式执行共用期间锁判定。
	w := &perstore.ExecutionPeriods{Business: "ENTRY", Companies: []string{d.CompanyKey}, From: day, Aliases: r.work.Aliases}
	rec := perstore.ExecutionRecord{Docket: d, At: r.work.Now}
	if err = rec.Periods(ctx, tx, w); err != nil {
		return err
	}
	if len(w.Locks) != 0 {
		return roles.ErrConflict
	}
	f.ActualAllowed = true
	return r.followups(ctx, tx, f)
}

// followups 本次报到的交接结果与尚未结算的具体事项分开读取。
func (r *reissueRepo) followups(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	d, v := r.work.Doc, f.Source.Fact
	ids, err := tx.HcmPerFollowup.Query().Where(l.TenantID(d.TenantID), l.BookID(d.BookID), l.ArrivalID(v.ID), l.EpisodeKey(v.Episode), l.CompanyKey(d.CompanyKey), l.SubjectKey(d.SubjectKey), l.SupersededAtIsNil(), l.ClosedAtIsNil()).Order(l.ByID()).IDs(ctx)
	if err != nil {
		return err
	}
	f.Unsettled = ids
	// 尚未建立雇佣，以本次报到当天的出勤跟进和登记依据核实承接状态。
	if err = r.visit.ReadAttendance(ctx, tx, d); err != nil {
		return err
	}
	item := r.visit.Followup
	if item.Status == "PENDING" && item.ClosedAt == nil && r.termination > 0 {
		return r.resumeAttendance(ctx, tx, f)
	}
	f.Resolved = item.Status == "CLOSED" && item.ClosedAt != nil || item.Status == "ACCEPTED" && item.ClosedAt == nil
	return nil
}

// noChanges 已终止不代表独立改期已结清，同根改动未办完时不得另发一单。
func (r *reissueRepo) noChanges(ctx context.Context, tx *ent.Tx) error {
	d := r.work.Doc
	doc := data.SeatDocument{TenantID: d.TenantID, BookID: d.BookID, CaseID: d.CaseID, RevisionID: d.RevisionID}
	err := doc.CheckChildren(ctx, tx)
	if errors.Is(err, orgfacts.ErrConflict) {
		return roles.ErrConflict
	}
	return err
}

// recordLink 新修订永久保留来源及结算范围。只记同一次报到的未结事项，不产生第二次报到。
func (r *reissueRepo) recordLink(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, p ReissuePlan) error {
	a, d := r.work.Actor, r.work.Doc
	link := perstore.ReissueBasis{Source: d.CaseID, Revision: d.RevisionID, Version: d.Version, Episode: p.Episode, Day: p.Day, Unsettled: p.Unsettled}
	// 只有直接进入核验且资料未变的新单可先送审，仍不写本人确认。
	if p.Stage == "VERIFY" && !r.materials.Changed {
		link.Confirmation = perstore.ReopenedFormDigest(row)
	}
	raw, err := json.Marshal(link)
	if err != nil {
		return err
	}
	// 证据和新登记使用同一命令，原单不写回。
	return tx.HcmPerEvidence.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).SetCommandID(r.issue.Registration.Command).
		SetEventKey("ENTRY_REISSUE").SetEdition(1).SetBasis(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).Exec(ctx)
}

// closeFacts 只读审批时锁定的出勤交接标识，不复制任何资料。
type closeFacts struct {
	Stop struct {
		Locked   string `json:"lockedHandoff"` // 经独立核实的实到锁期
		Report   int64  `json:"report"`        // 原报到
		Handoff  int64  `json:"handoff"`       // 原出勤跟进
		Evidence int64  `json:"evidence"`      // 原登记凭据
	} `json:"stop"` // 该代终止时的处置事实
}

// resumeAttendance 原日期已解锁时，允许按独立终止的核清依据接续尚未结清的同一出勤项。
func (r *reissueRepo) resumeAttendance(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	k := f.Source.Key
	event := fmt.Sprintf("CLOSE-%d-%d", k.Execution, k.Generation)
	proof, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(k.Scope.Tenant), ev.BookID(k.Scope.Book),
		ev.RevisionID(k.Revision), ev.CommandID(r.termination), ev.EventKey(event)).Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	// 原凭据可核验且没有换版才可沿用，绝不据此关闭未结事项。
	var raw closeFacts
	if proof.Digest == "" || json.Unmarshal(proof.Basis, &raw) != nil {
		return roles.ErrConflict
	}
	s := raw.Stop
	f.Resolved = s.Locked != "" && s.Locked == r.visit.LockedHandoffDigest() &&
		s.Report == f.Source.Fact.ID && s.Handoff == r.visit.Followup.ID && s.Evidence == r.visit.Proof.ID
	return nil
}
