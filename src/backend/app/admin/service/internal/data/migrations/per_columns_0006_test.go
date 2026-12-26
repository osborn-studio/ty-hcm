// 按批准设计逐列独立核对号主、岗位和发放依据，不依赖实体代码生成期望。
package migrations

import "testing"

// periodColumns6 期间均左闭右开，依据列须能回指原修订。
func periodColumns6() map[string]string {
	const days = "valid_from:D valid_until:D? "
	const origin = "origin_book_id:I revision_id:I "
	return map[string]string{
		"series":      tenant5 + "company_key:K prefix:C59 counter_id:I verified_max:N policy_id:I checked_at:Z state:S generation:I check_revision_id:I max_issued:N last_seq:N=0",
		"staff_owner": tenant0004 + "company_key:K staff_no:K subject_key:K proof_key:L revision_id:I",
		"number_hold": tenant5 + "case_id:I series_id:I revision_id:I accept_no:L accepted_at:Z accept_seq:I generation:I state:S owner_id:I? ended_at:Z?",
		// 核定额度、待遇与期间闭锁。
		"capacity":    tenant5 + days + "company_key:K org_id:I position_key:K quota_key:K limit_count:N policy_id:I superseded_by:I?",
		"pay":         tenant0004 + days + origin + "employment_id:I pay_group:K currency:C3 unit_key:K amount_id:I policy_id:I replaced_by:I?",
		"period_lock": book5 + days + "company_key:K business_code:K policy_id:I activated_at:Z revoked_at:Z? proof_key:L",
		// 工号用途、岗位和不可变签发片。
		"staff_use":    tenant5 + days + origin + "company_key:K person_id:I employment_id:I? owner_id:I identifier_id:I? role:S replaced_by:I?",
		"post_version": tenant0004 + days + "policy_id:I company_key:K employer_key:K book_id:I org_id:I org_version_id:I department_id:I position_key:K position_id:I reports_to:K? location_key:K quota_key:K replaced_by:I?",
		"slice_proof":  book0004 + "slice_id:I pay_id:I use_id:I revision_id:I source_rows:J basis_digest:K",
	}
}

// TestPER0006PeriodColumns 拒绝遗漏、冗余、可空性错误或数值和字符宽度不符。
func TestPER0006PeriodColumns(t *testing.T) {
	checkPERModelColumns(t, periodColumns6())
}
