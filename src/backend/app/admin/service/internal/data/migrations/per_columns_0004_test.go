// 按设计 15.2 的字段简记核对兼容表，不以生成代码反向生成预期。
package migrations

import (
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"strings"
	"testing"
)

// I 表示 bigint，S、K、L 分别是 24、64、128 字符。问号表示可空，等号标记默认值。
const (
	tenant0004  = "id:I created_at:Z=now tenant_id:I "
	book0004    = tenant0004 + "book_id:I "
	version0004 = "version:I=1 updated_at:Z=now "
	actor0004   = "member_id:I binding_id:I actor_key:K principal_key:K? command_id:I reason_ref:I? "
)

// columns0004 覆盖三张开户表和六张办理表的全部实际列。
func columns0004() map[string]string {
	return map[string]string{
		"registration": tenant0004 + version0004 + "reg_key:K company_key:K? subject_key:K issue_book_id:I issuer_member:I template_id:I? scope_digest:K verified_ref:L? body_digest:K? case_id:I? alias_id:I? state:S",
		"entry_access": book0004 + version0004 + "case_id:I registration_id:I user_id:I member_id:I binding_id:I? epoch:I dedicated:B=false state:S expires_at:Z?",
		"activation":   tenant0004 + "user_id:I credential_id:I epoch:I issue_no:I kind:S command_id:I operator_id:I expires_at:Z",
		// 原单、参与链与冲突键。
		"docket": book0004 + version0004 + "case_id:I root_case_id:I revision_id:I parent_revision_id:I? kind:S subject_key:K person_id:I? employment_id:I? company_key:K org_id:I other_org_id:I? " +
			"owner_member:I owner_binding_id:I owner_epoch:I=1 match_epoch:I=1 effective_on:D? stage:S fill_mode:S writer_ref:L? fill_epoch:I allowed_fields:J basis_digest:K form:J",
		"involvement": book0004 + actor0004 + "case_id:I revision_id:I root_case_id:I role_code:S role_binding_id:I role_member_id:I role_person_key:K role_principal_key:K? owner_epoch:I basis_digest:K",
		"exclusion":   tenant0004 + version0004 + "subject_key:K company_key:K? case_id:I revision_id:I kind:S slot_key:K from_day:D? until_day:D? closed_at:Z?",
		// 核查、候选池与逐版证据。
		"review": book0004 + version0004 + actor0004 + "revision_id:I kind:S object_key:L candidate_id:I? match_epoch:I? set_digest:K? photo_state:S? proof_id:I? basis_digest:K generation:N verdict:S? source_key:L? state:S " +
			"check_member_id:I? check_binding_id:I? check_actor_key:K? check_principal_key:K? check_command_id:I? decided_at:Z?",
		"task_pool": book0004 + version0004 + "task_id:I? review_id:I? generation:N member_id:I binding_id:I actor_key:K principal_key:K? source_key:L basis_digest:K closed_at:Z?",
		"evidence":  book0004 + actor0004 + "revision_id:I event_key:K edition:I basis:J digest:K followup_id:I? proof_kind:S? proof_key:K? reply_to:I?",
	}
}

// columnQuery0004 仅接受准确的物理类型、空值规则与默认表达式。
const columnQuery0004 = `SELECT table_name,column_name,
 CASE data_type WHEN 'bigint' THEN 'I' WHEN 'integer' THEN 'N' WHEN 'boolean' THEN 'B'
 WHEN 'timestamp with time zone' THEN 'Z' WHEN 'date' THEN 'D' WHEN 'jsonb' THEN 'J'
 WHEN 'character varying' THEN CASE character_maximum_length WHEN 24 THEN 'S' WHEN 64 THEN 'K'
 WHEN 128 THEN 'L' WHEN 3 THEN 'C3' WHEN 59 THEN 'C59' ELSE '其他宽度' END ELSE data_type END ||
 CASE WHEN is_nullable='YES' THEN '?' ELSE '' END ||
 CASE WHEN column_name='id' AND (is_identity='YES' OR column_default LIKE 'nextval(%') THEN ''
 WHEN column_name='id' THEN '=无自增' WHEN column_default IS NULL THEN ''
 WHEN column_default='CURRENT_TIMESTAMP' THEN '=now' ELSE '='||column_default END
 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=ANY($1)`

// TestPER0004ModelColumns 缺列、多列和属性偏差均逐列拒绝，数据库只查询一次。
func TestPER0004ModelColumns(t *testing.T) {
	want := map[string]string{}
	var names []string
	for name, line := range columns0004() {
		table := "hcm_per_" + name
		names = append(names, table)
		for _, column := range strings.Fields(line) {
			k, v, _ := strings.Cut(column, ":")
			want[table+"."+k] = v
		}
	}
	// 实测列逐个消去，缺表时其所有字段都会留下。
	consume0004Columns(t, names, want)
	for k := range want {
		t.Error("缺列", k)
	}
}

// consume0004Columns 检查未知列及属性不同，只有名称和类型进入失败信息。
func consume0004Columns(t *testing.T, names []string, want map[string]string) {
	rows, err := orgDB(t).QueryContext(t.Context(), columnQuery0004, pq.Array(names))
	checkOK(t, err)
	defer cleanup.Finish(rows.Close)
	for rows.Next() {
		var table, column, spec string
		checkOK(t, rows.Scan(&table, &column, &spec))
		key := table + "." + column
		// 实际类型、可空性和默认值均须一致。
		if want[key] != spec {
			t.Errorf("%s 列定义为 %s，期望 %s", key, spec, want[key])
		}
		delete(want, key)
	}
	checkOK(t, rows.Err())
}
