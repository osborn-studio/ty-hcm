// 按设计 15.2 独立列出字段契约，沿用上卡对真实目录的逐列检查。
package migrations

import (
	"strings"
	"testing"
)

const (
	// 人事资料在企业内分版，上传在来源账套内分版。
	tenant5 = tenant0004 + version0004
	book5   = book0004 + version0004
	// 记录人不自动附加原因引用。
	actor5 = "member_id:I binding_id:I actor_key:K principal_key:K? command_id:I "
)

// materialColumns5 只列业务预期，与实体生成相互独立。
func materialColumns5() map[string]string {
	return map[string]string{
		"profile":     tenant5 + "person_id:I field_code:S edition:I secret_id:I? revision_id:I? command_id:I active_from:Z active_until:Z?",
		"secret":      tenant5 + "uid:K item:S case_id:I? batch_id:I? command_id:I? person_id:I? cipher:bytea? object_key:L? key_version:N digest:K marker:K? purged_at:Z? erase_state:S='OPEN'::character_varying erase_epoch:N=0",
		"asset":       tenant5 + "secret_id:I file_ref_id:I? artifact_id:I? category:S seq:N edition:I field_set:J size_bytes:I first_at:Z superseded_at:Z?",
		"recognition": tenant5 + "asset_id:I field_code:S engine_version:K basis_digest:K result_secret_id:I? state:S verdict:S? lease_until:Z?",
		// 查阅凭据和读写职责分别留存。
		"view_log":     book0004 + "user_id:I binding_id:I purpose:S case_id:I? person_id:I? field_code:S secret_id:I trace_key:L scope_digest:K revision_id:I? task_id:I? generation:N? pool_id:I? review_id:I? owner_epoch:I? set_digest:K? asset_id:I? read_key:K phase:S",
		"stewardship":  tenant5 + "company_key:K member_id:I binding_id:I actor_key:K start_command_id:I end_command_id:I? ended_at:Z?",
		"field_policy": tenant5 + actor0004 + "company_key:K org_id:I? edition:I mode:S matrix:J ended_at:Z?",
		"retention":    tenant5 + "secret_id:I company_key:K? book_id:I case_id:I? employment_id:I? subject_key:K? profile_id:I? scope_key:K from_at:Z use_until:Z? due_at:Z? state:S closed_at:Z?",
		// 上传、暂留和旧资料映射。
		"upload":      book5 + actor5 + "root_id:I attempt:N target_key:L first_at:Z deadline:Z expected_digest:K batch_id:I? asset_id:I? state:S",
		"part":        book5 + "upload_id:I ordinal:N object_key:L digest:K size_bytes:I state:S",
		"import_line": tenant5 + "attempt_key:K prior_id:I? subject_key:K company_key:K staff_no:K? registration_id:I? batch_id:I group_id:I item_id:I row_no:N book_id:I source_book_id:I command_id:I? case_id:I? revision_id:I? review_id:I? state:S",
		"hold":        tenant5 + "retention_id:I followup_id:I prior_id:I? reason_code:S ended_at:Z?",
		"note":        tenant0004 + actor5 + "employment_id:I edition:I secret_id:I? cleared:B=false",
		"archive_map": tenant0004 + "object_kind:S row_id:I field_code:K edition:I original_digest:K proof_ref:L secret_id:I? state:S command_id:I",
	}
}

// TestPER0005MaterialColumns 所有列名、类型、可空性、默认值逐一与数据库核对。
func TestPER0005MaterialColumns(t *testing.T) {
	checkPERModelColumns(t, materialColumns5())
}

// checkPERModelColumns 对当前组逐一消去已匹配的列名及其预期定义。
func checkPERModelColumns(t *testing.T, columns map[string]string) {
	t.Helper()
	var names []string
	want := make(map[string]string)
	// 设计简记中的类型空格只在默认表达式里展开。
	for suffix, cols := range columns {
		name := "hcm_per_" + suffix
		names = append(names, name)
		for _, col := range strings.Fields(cols) {
			key, spec, _ := strings.Cut(col, ":")
			want[name+"."+key] = strings.ReplaceAll(spec, "character_varying", "character varying")
		}
	}
	// 复用真实目录查询，同时拒绝缺列和多列。
	consume0004Columns(t, names, want)
	for name := range want {
		t.Error("未找到模型列", name)
	}
}
