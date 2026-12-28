// 消息的来源核实结果由追加的核实或失效事实判定，原消息和报到事实均不可改写。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// arrivalIssueState 返回异议当前核实结果：VERIFY、INVALID 或空值待核。
func arrivalIssueState(rows []*ent.HcmPerArrival, issue *ent.HcmPerArrival) string {
	for _, row := range rows {
		// 核实结论必须指向同一原异议。
		if row.RevisionID != issue.RevisionID || row.PriorID == nil || *row.PriorID != issue.ID {
			continue
		}
		// 核实或失效是异议的最终结果。
		if row.Kind == "VERIFY" || row.Kind == "INVALID" {
			return row.Kind
		}
	}
	return ""
}

// arrivalAbsenceBlocked 未核实消息/异议、已核实属实或任何非失效事实都阻断未入职确认。
func arrivalAbsenceBlocked(rows []*ent.HcmPerArrival) bool {
	for _, row := range rows {
		// 已失效结论不阻断。
		if row.Kind == "INVALID" {
			continue
		}
		// 已核实失效的消息和异议不阻断。
		if row.Kind == "MESSAGE" && perstore.ArrivalMessageState(rows, row) == "INVALID" {
			continue
		}
		// 已核实失效的异议不阻断。
		if (row.Kind == "OBJECTION" || row.Kind == "MISMATCH") && arrivalIssueState(rows, row) == "INVALID" {
			continue
		}
		return true
	}
	return false
}

// arrivalStopIgnore 结论和已核清的原事实不充当报到，独立终止仍须核对实到及交接。
func arrivalStopIgnore(rows []*ent.HcmPerArrival, row *ent.HcmPerArrival) bool {
	switch row.Kind {
	case "INVALID", "VERIFY":
		return true
	case "MESSAGE":
		return perstore.ArrivalMessageState(rows, row) != ""
	case "OBJECTION", "MISMATCH":
		return arrivalIssueState(rows, row) != ""
	default:
		return false
	}
}

// arrivalTerminationBlocked 未核清的消息、对不上或本人异议不得绕过核实直接终止。
func arrivalTerminationBlocked(rows []*ent.HcmPerArrival) bool {
	for _, row := range rows {
		// 预检和关单核对采用同一核实口径，报到与亲验另由关单核对。
		switch row.Kind {
		case "MESSAGE", "OBJECTION", "MISMATCH":
			if !arrivalStopIgnore(rows, row) {
				return true
			}
		}
	}
	return false
}

// stopPrecheck 任何入职独立终止前都复核本单消息是否已核清。
func (t *entryExecution) stopPrecheck(action string) error {
	if action != "TERMINATE" || t.business() != "ENTRY" {
		return nil
	}
	// 正式入职已在受阻判定时锁定全量事实，旧入口仍单独读取。
	if t.stop != nil {
		if arrivalTerminationBlocked(t.stop.rows) {
			return ErrConflict
		}
		return nil
	}
	// 未登记正式报到证据的旧入口，仅核实当前修订的消息。
	d := t.registered.Docket
	rows, err := t.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID), fact.RevisionID(d.RevisionID)).All(t.ctx)
	if err != nil {
		return err
	}
	if needsArrivalReport(rows, d.RevisionID) || arrivalTerminationBlocked(rows) {
		return ErrConflict
	}
	return nil
}

// loadCorrection 只从已批正式入职的本修订异议恢复纠错依据，消息核实不表示资料错误。
func (t *entryExecution) loadCorrection(action string) error {
	if t.body.Issued == nil || (action != "BLOCK" && action != "TERMINATE" && action != "RESTORE") {
		return nil
	}
	rows, err := t.stopRows()
	if err != nil {
		return err
	}
	// 单次事务的预检与签署复用同一批不可变事实。
	t.stop = &EntryStopFacts{rows: rows, Exhausted: t.exhaustion != nil, Correction: verifiedCorrection(rows, t.row.ID)}
	return nil
}

// verifiedCorrection 核实必须直接指向同次资料异议，且具备密封说明及核准摘要。
func verifiedCorrection(rows []*ent.HcmPerArrival, revision int64) *ent.HcmPerArrival {
	issues := make(map[int64]*ent.HcmPerArrival)
	var latest *ent.HcmPerArrival
	for _, r := range rows {
		if r.RevisionID != revision {
			continue
		}
		if r.Kind == "OBJECTION" || r.Kind == "MISMATCH" {
			issues[r.ID] = r
			continue
		}
		// 按事实序号、编号读取，结论必须是相同事件的下一版。
		issue := issues[valueOf(r.PriorID)]
		if r.Kind == "VERIFY" && issue != nil && r.EpisodeKey == issue.EpisodeKey && r.FactNo == issue.FactNo+1 &&
			r.ReasonRef != nil && r.ProofRef != "" && r.BasisDigest != "" && r.CommandID > 0 {
			latest = r
		}
	}
	return latest
}

// needsArrivalReport 消息已核实本人到店，仍须同修订的正式报到给出真实日期。
func needsArrivalReport(rows []*ent.HcmPerArrival, revision int64) bool {
	verified := false
	for _, r := range rows {
		if r.RevisionID != revision {
			continue
		}
		if r.Kind == "REPORT" {
			return false
		}
		// 消息所指日期只作来源说明，不能用于补写实际日。
		if r.Kind == "MESSAGE" && perstore.ArrivalMessageState(rows, r) == "VERIFY" {
			verified = true
		}
	}
	return verified
}

// checkFactState 受阻只允许有完整到岗权限的人补记已核实来过的首次正式报到。
func (v *ArrivalWork) checkFactState(kind string) error {
	e, d := v.exec, v.docket
	if e.current.State == "READY" {
		return nil
	}
	if kind != "REPORT" || e.current.State != "BLOCKED" || d.Kind != "ENTRY" || !e.arrivalPermit() {
		return ErrConflict
	}
	// 当前身份及授权已核对，仍须核实原单消息，禁止借受阻补记其他事实。
	rows, err := e.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID), fact.RevisionID(d.RevisionID)).ForShare().All(e.ctx)
	if err != nil {
		return err
	}
	if !needsArrivalReport(rows, d.RevisionID) {
		return ErrConflict
	}
	return nil
}
