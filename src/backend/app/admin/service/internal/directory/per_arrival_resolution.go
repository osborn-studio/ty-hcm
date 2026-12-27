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

// arrivalAbsenceBlocked 未核实消息、已核实属实或任何非失效事实都阻断未入职确认。
func arrivalAbsenceBlocked(rows []*ent.HcmPerArrival) bool {
	for _, row := range rows {
		if row.Kind == "INVALID" {
			continue
		}
		if row.Kind == "MESSAGE" && arrivalMessageState(rows, row) == "INVALID" {
			continue
		}
		return true
	}
	return false
}

// arrivalStopIgnore 独立终止只忽略已失效消息及其失效事实，未核清或核实时仍阻断。
func arrivalStopIgnore(rows []*ent.HcmPerArrival, row *ent.HcmPerArrival) bool {
	if row.Kind == "INVALID" {
		return true
	}
	if row.Kind != "MESSAGE" {
		return false
	}
	state := arrivalMessageState(rows, row)
	return state == "INVALID" || state == "COVERED"
}

// arrivalTerminationBlocked 终止前未核清消息或已核实属实均不得绕过核实闭单。
func arrivalTerminationBlocked(rows []*ent.HcmPerArrival) bool {
	for _, row := range rows {
		switch row.Kind {
		case "VERIFY", "OBJECTION", "MISMATCH", "NO_SHOW":
			return row.Kind == "VERIFY" || row.Kind == "OBJECTION" || row.Kind == "MISMATCH"
		case "MESSAGE":
			state := arrivalMessageState(rows, row)
			if state == "" || state == "VERIFY" {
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
