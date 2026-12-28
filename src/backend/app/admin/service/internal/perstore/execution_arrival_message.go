// 首次确认、独立终止和追加核实按同一条消息判定亲验的覆盖范围。
package perstore

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// ArrivalMessageState 优先取指向这条消息的核实结论，无结论时核对亲验。
func ArrivalMessageState(rows []*ent.HcmPerArrival, msg *ent.HcmPerArrival) string {
	var report *ent.HcmPerArrival
	for _, row := range rows {
		// 不得借用其他修订的报到或核实记录。
		if row.RevisionID != msg.RevisionID {
			continue
		}
		if row.Kind == "REPORT" && row.PriorID == nil && row.ActualDay != nil {
			report = row
		}
		if row.PriorID != nil && *row.PriorID == msg.ID && (row.Kind == "VERIFY" || row.Kind == "INVALID") {
			return row.Kind
		}
	}
	// 有效亲验可覆盖更早的消息和同日补报。
	if report != nil && arrivalCoveredByInspection(rows, report, msg) {
		return "COVERED"
	}
	return ""
}

// arrivalCoveredByInspection 核对亲验所指报到与登记顺序，同一时刻按事实主键区分先后。
func arrivalCoveredByInspection(rows []*ent.HcmPerArrival, report, msg *ent.HcmPerArrival) bool {
	sameDay := ArrivalReportedDay(msg) == report.ActualDay.Format(time.DateOnly)
	for _, visit := range rows {
		// 仅使用本修订指向本次正式报到的亲验。
		if visit.Kind != "INSPECT" || visit.RevisionID != report.RevisionID || visit.PriorID == nil || *visit.PriorID != report.ID {
			continue
		}
		if sameDay || msg.CreatedAt.Before(visit.CreatedAt) || msg.CreatedAt.Equal(visit.CreatedAt) && msg.ID < visit.ID {
			return true
		}
	}
	return false
}

// ArrivalReportedDay 从受控引用中还原消息所指业务日，其他事实不返回消息日。
func ArrivalReportedDay(row *ent.HcmPerArrival) string {
	if row.Kind != "MESSAGE" {
		return ""
	}
	const marker = ":day="
	index := strings.Index(row.ProofRef, marker)
	if index < 0 {
		return ""
	}
	day := row.ProofRef[index+len(marker):]
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ""
	}
	return day
}
