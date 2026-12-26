// 号主、号码队列与工资片的逻辑引用按原属企业与账套反查。
package migrations

import (
	"testing"
)

// TestPER0006HistoryKeys 核实号主、受理依据、岗位版与签发片涉及的完整物理键。
func TestPER0006HistoryKeys(t *testing.T) {
	got := actualKeys5(t)
	// 逐表比对一次查回的完整列序。
	for table, fields := range historyKeys6() {
		prefix := "tenant_id,"
		// 签发证据必须按账套隔离。
		if table == "slice_proof" {
			prefix += "book_id,"
		}
		checkPeriodKeys6(t, got, table+"/"+prefix, fields)
	}
	// 每个签发片只能有一条证据。
	if !got["slice_proof/!tenant_id,book_id,slice_id"] {
		t.Fatal("签发片须唯一对应证据")
	}
}

// historyKeys6 复合查询用完整列序，已由企业级唯一或队列前缀覆盖的列不另造索引。
func historyKeys6() map[string]string {
	return map[string]string{
		"series":       "policy_id check_revision_id",
		"staff_owner":  "subject_key,company_key proof_key revision_id",
		"number_hold":  "case_id owner_id revision_id accept_no series_id,state,accepted_at,accept_seq",
		"staff_use":    "owner_id,valid_from company_key person_id employment_id identifier_id replaced_by revision_id origin_book_id",
		"post_version": "reports_to,valid_from policy_id company_key employer_key book_id org_id org_version_id department_id position_key position_id location_key quota_key replaced_by",
		"slice_proof":  "pay_id use_id revision_id",
	}
}
