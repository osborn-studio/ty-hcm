// 按设计第 15.2 节核对报到、处置、交接及授权依据的列与账套反查路径。
package migrations

import (
	"strings"
	"testing"
)

// actionColumns7 报到事实和查验尝试只追加，其余六表携带版本和更新时间。
func actionColumns7() map[string]string {
	// 未完成双人复核时允许整组复核身份留空。
	const checker = "check_member_id:I? check_binding_id:I? check_actor_key:K? check_principal_key:K? check_command_id:I? "
	return map[string]string{
		"arrival":      book0004 + actor0004 + "case_id:I revision_id:I prior_id:I? episode_key:K fact_no:I kind:S actual_day:D? inspected_at:Z? proof_ref:L basis_digest:K lock_id:I?",
		"decision":     book5 + actor0004 + checker + "revision_id:I execution_id:I? kind:S execution_version:I? instruction_generation:I? block_id:I? basis_digest:K state:S evidence_ref:L? decided_at:Z?",
		"exit_current": book5 + "employment_id:I revision_id:I approval_id:I prior_id:I? last_day:D submit_binding_id:I cut_at:Z? state:S closed_at:Z? cutoff_epoch:I=1 cut_key:L?",
		// 未建雇佣时保留报到关联，跟进与投递各自记录承接或回执。
		"followup": book5 + "case_id:I revision_id:I episode_key:K company_key:K subject_key:K from_day:D? until_day:D? edition:I routing:S origin_line_key:L " +
			"correction_key:K? handoff_id:I? superseded_at:Z? arrival_id:I? employment_id:I? kind:S item_key:K owner_member:I proof_ref:L prior_id:I? status:S accepted_at:Z? closed_at:Z? reason_ref:I?",
		"delivery": book5 + "revision_id:I? command_id:I instruction_key:L followup_id:I? receipt_key:L? kind:S target_ref:L payload_digest:K state:S attempt:N=0 lease_until:Z? next_at:Z receipt_ref:L?",
		// 原指令、改期执行和亲验记录分别保留来源。
		"instruction":   book5 + "execution_id:I generation:I amend_id:I? effective_day:D due_at:Z inspection_id:I? input_digest:K basis_digest:K current_block_id:I? sealed_at:Z?",
		"arrival_check": book0004 + "case_id:I revision_id:I arrival_id:I inspection_id:I? try_key:K change_revision_id:I? entry_exec_id:I change_exec_id:I? edition:I state:S blocks:J command_id:I",
		"grant_basis":   book5 + "kind:S grant_row_id:I source_key:K binding_id:I access_link_id:I? proof_ref:L start_at:Z end_at:Z? state:S",
	}
}

// TestPER0007ActionColumns 一次核验八表的列集合、类型、空值规则和默认值。
func TestPER0007ActionColumns(t *testing.T) {
	checkPERModelColumns(t, actionColumns7())
}

// actionIndexes7 按账套列出关联反查和队列列序，企业级唯一约束单独验收。
func actionIndexes7() map[string]string {
	// 记录人和复核人按各自身份反查，记录命令可用复合唯一键定位。
	const actor = "member_id binding_id actor_key principal_key command_id reason_ref "
	const checker = "check_member_id check_binding_id check_actor_key check_principal_key check_command_id "
	return map[string]string{
		"arrival":      actor + "case_id,id revision_id prior_id episode_key proof_ref lock_id",
		"decision":     actor + checker + "revision_id execution_id,execution_version,kind block_id evidence_ref",
		"exit_current": "employment_id revision_id approval_id prior_id submit_binding_id state,last_day",
		// 承接人队列和来源行检索使用不同的前导列。
		"followup":      "case_id revision_id handoff_id arrival_id employment_id prior_id reason_ref proof_ref subject_key owner_member,status,id company_key,subject_key,origin_line_key,from_day",
		"delivery":      "revision_id command_id followup_id state,next_at,id",
		"instruction":   "execution_id amend_id inspection_id current_block_id due_at,sealed_at",
		"arrival_check": "case_id,arrival_id,id revision_id arrival_id inspection_id change_revision_id entry_exec_id change_exec_id command_id",
		"grant_basis":   "grant_row_id binding_id,end_at access_link_id source_key proof_ref",
	}
}

// actionPrefixes7 从无条件普通键和唯一键提取左前缀，按完整列名截断。
func actionPrefixes7(keys map[string]bool) map[string]bool {
	prefixes := make(map[string]bool)
	// 条件索引不能覆盖全部历史，企业级索引不能冒充账套索引。
	for key := range keys {
		table, columns, _ := strings.Cut(key, "/")
		columns = strings.TrimPrefix(columns, "!")
		// 只保留能从所属企业和账套开始定位的完整路径。
		if strings.Contains(columns, "?") || !strings.HasPrefix(columns, "tenant_id,book_id,") {
			continue
		}
		// 复合键已支持左侧列的反查，无需重复建键。
		for columns != "tenant_id,book_id" {
			prefixes[table+"/"+columns] = true
			columns = columns[:strings.LastIndexByte(columns, ',')]
		}
	}
	return prefixes
}

// TestPER0007ActionIndexes 一次读取有效索引，逐表报告缺失的账套反查路径。
func TestPER0007ActionIndexes(t *testing.T) {
	prefixes := actionPrefixes7(actualKeys5(t))
	// 复用列序检查，保留每个缺项的表名和账套前缀。
	for table, fields := range actionIndexes7() {
		checkPeriodKeys6(t, prefixes, table+"/tenant_id,book_id,", fields)
	}
}
