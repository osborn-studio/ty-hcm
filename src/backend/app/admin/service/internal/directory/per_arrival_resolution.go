// 消息的来源核实结果由追加的核实或失效事实判定，原消息和报到事实均不可改写。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
)

// arrivalCoveredByInspection 正式报到加亲自查验后，该查验即算核实同一修订内的消息。
func arrivalCoveredByInspection(rows []*ent.HcmPerArrival) bool {
	reported := false
	// 先确认同修订存在首次报到事实。
	for _, row := range rows {
		if row.Kind == "REPORT" && row.PriorID == nil {
			reported = true
		}
	}
	if !reported {
		return false
	}
	// 再确认存在指向报到的亲自查验事实。
	for _, row := range rows {
		if row.Kind == "INSPECT" && row.PriorID != nil {
			return true
		}
	}
	return false
}

// arrivalMessageState 返回消息当前核实结果：VERIFY、INVALID、COVERED 或空值待核。
func arrivalMessageState(rows []*ent.HcmPerArrival, msg *ent.HcmPerArrival) string {
	if arrivalCoveredByInspection(rows) {
		return "COVERED"
	}
	for _, row := range rows {
		if row.RevisionID != msg.RevisionID || row.PriorID == nil || *row.PriorID != msg.ID {
			continue
		}
		if row.Kind == "VERIFY" || row.Kind == "INVALID" {
			return row.Kind
		}
	}
	return ""
}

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
		if row.Kind == "MESSAGE" && arrivalMessageState(rows, row) == "INVALID" {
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
		return arrivalMessageState(rows, row) != ""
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
	d := t.registered.Docket
	rows, err := t.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID), fact.RevisionID(d.RevisionID)).All(t.ctx)
	if err != nil {
		return err
	}
	if arrivalTerminationBlocked(rows) {
		return ErrConflict
	}
	return nil
}
