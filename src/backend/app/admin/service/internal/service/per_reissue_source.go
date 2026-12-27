// 结束资格从原修订、执行封代及实际报到核实。已关联重试不再改变任何使用期限。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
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
	return r.arrival(ctx, tx, f, row)
}

// arrival 真实未到不含实际日，同一天有异议或仍需核实时不得按未到处理。
func (r *reissueRepo) arrival(ctx context.Context, tx *ent.Tx, f *ReissueScope, decision *ent.HcmPerDecision) error {
	d := r.work.Doc
	rows, err := tx.HcmPerArrival.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID)).Order(ent.Asc(a.FieldFactNo)).All(ctx)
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
	row := rows[0]
	if len(rows) != 1 || row.Kind != "NO_SHOW" || row.RevisionID != r.work.Doc.RevisionID || row.CommandID != decision.CommandID || row.ActualDay != nil {
		return roles.ErrConflict
	}
	f.Source.Fact = ArrivalFact{ID: row.ID, Edition: row.FactNo, State: "ABSENT", ReportedAt: row.CreatedAt}
	return nil
}

// actual 无法判清本次报到、已核日期和交接时拒绝重新发单。
func (r *reissueRepo) actual(f *ReissueScope, rows []*ent.HcmPerArrival) error {
	first := rows[0]
	if first.Kind != "REPORT" || first.ActualDay == nil || first.RevisionID != r.work.Doc.RevisionID {
		return roles.ErrConflict
	}
	for _, v := range rows[1:] {
		if v.Kind != "INSPECT" || v.EpisodeKey != first.EpisodeKey || v.ActualDay == nil || !v.ActualDay.Equal(*first.ActualDay) {
			return roles.ErrConflict
		}
	}
	// 核查首次报到来源，后继亲验不能代替实际凭据。
	src, err := strconv.ParseInt(first.ProofRef, 10, 64)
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
	// 未结事项已逐项查明可随新单接续；全部结清时仍须有已确认的原报到交接回执。
	confirmed, err := tx.HcmPerHandoff.Query().Where(h.TenantID(d.TenantID), h.BookID(d.BookID), h.RevisionID(d.RevisionID), h.Kind("ATTENDANCE"), h.State("CONFIRMED"), h.ReceiptRefNotNil()).Exist(ctx)
	f.Resolved = len(ids) > 0 || confirmed
	return err
}

// noChanges 已终止不代表独立改期已结清，同根改动未办完时不得另发一单。
func (r *reissueRepo) noChanges(ctx context.Context, tx *ent.Tx) error {
	d := r.work.Doc
	busy, err := tx.HcmPerDocket.Query().Where(docket.TenantID(d.TenantID), docket.RootCaseID(d.CaseID), docket.CaseIDNEQ(d.CaseID),
		docket.StageNotIn("CANCELLED", "TERMINATED", "APPLIED", "COMPLETED")).Exist(ctx)
	if err == nil && busy {
		return roles.ErrConflict
	}
	return err
}

// recordLink 新修订永久保留来源及结算范围。只记同一次报到的未结事项，不产生第二次报到。
func (r *reissueRepo) recordLink(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, p ReissuePlan) error {
	a, d := r.work.Actor, r.work.Doc
	link := struct {
		Source    int64   // 原单
		Revision  int64   // 结束修订
		Version   int64   // 结束版
		Episode   string  // 原报到键
		Day       string  // 核准日期
		Unsettled []int64 // 同一次报到尚未结清的事项
	}{d.CaseID, d.RevisionID, d.Version, p.Episode, p.Day, p.Unsettled}
	raw, err := json.Marshal(link)
	if err != nil {
		return err
	}
	// 证据和新登记使用同一命令，原单不写回。
	return tx.HcmPerEvidence.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).SetCommandID(r.issue.Registration.Command).
		SetEventKey("ENTRY_REISSUE").SetEdition(1).SetBasis(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).Exec(ctx)
}
