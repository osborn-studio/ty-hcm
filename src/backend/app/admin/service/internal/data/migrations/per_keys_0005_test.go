// 一次读取实际生效的索引，核对唯一性、所有键顺序、部分条件和可反查性。
package migrations

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"strings"
	"testing"
)

// materialKeys5 按设计逐表指定唯一键和队列，感叹号为唯一，星号为企业级。
func materialKeys5() map[string]string {
	return map[string]string{
		"profile":     "!person_id,field_code,edition secret_id revision_id command_id",
		"secret":      "!uid person_id,item marker case_id batch_id command_id object_key",
		"asset":       "!secret_id !file_ref_id?file_ref_id_is_not_null artifact_id",
		"recognition": "!asset_id,field_code,engine_version,basis_digest state,lease_until,id result_secret_id",
		"view_log":    "user_id,created_at secret_id,created_at !read_key,phase binding_id case_id person_id trace_key revision_id task_id pool_id review_id asset_id",
		// 责任人按自然人，组织键为空的公司级规则同样必须唯一。
		"stewardship":  "!company_key,actor_key?ended_at_is_null company_key member_id binding_id actor_key start_command_id end_command_id",
		"field_policy": "!company_key,edition?org_id_is_null !company_key,org_id,edition?org_id_is_not_null !company_key?org_id_is_null_and_ended_at_is_null !company_key,org_id?org_id_is_not_null_and_ended_at_is_null company_key org_id member_id binding_id actor_key principal_key command_id reason_ref",
		"retention":    "!secret_id,scope_key,from_at state,due_at,id employment_id,state subject_key,state,due_at,id case_id book_id company_key profile_id scope_key",
		"upload":       "!root_id,attempt state,deadline target_key,first_at member_id binding_id actor_key principal_key command_id batch_id asset_id",
		"part":         "!upload_id,ordinal *!object_key",
		// 来源账套与业务账套分列。
		"import_line": "!item_id !attempt_key,book_id,row_no subject_key,company_key registration_id prior_id company_key staff_no batch_id group_id book_id source_book_id command_id case_id revision_id review_id",
		"hold":        "!retention_id,followup_id followup_id,ended_at prior_id",
		"note":        "!employment_id,edition employment_id,created_at secret_id member_id binding_id actor_key principal_key command_id",
		"archive_map": "!object_kind,row_id,field_code,edition secret_id row_id proof_ref command_id",
	}
}

// catalogKeys5 不依赖名称，只读取有效 B 树的物理键和实际谓词。
const catalogKeys5 = `SELECT substr(c.relname,9),i.indisunique,
 (SELECT string_agg(pg_get_indexdef(i.indexrelid,n,true),',' ORDER BY n) FROM generate_series(1,i.indnkeyatts) n),
 coalesce(lower(translate(pg_get_expr(i.indpred,i.indrelid),' ()','_')),'')
 FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid JOIN pg_class k ON k.oid=i.indexrelid
 JOIN pg_am a ON a.oid=k.relam WHERE c.relnamespace=current_schema()::regnamespace
 AND starts_with(c.relname,'hcm_per_') AND i.indisvalid AND i.indisready AND a.amname='btree'`

// actualKeys5 企业级和账套级必须有各自前缀，不能拿后置列充数。
func actualKeys5(t *testing.T) map[string]bool {
	rows, err := orgDB(t).QueryContext(t.Context(), catalogKeys5)
	checkOK(t, err)
	defer cleanup.Finish(rows.Close)
	got := make(map[string]bool)
	// 带条件的索引不能替代无条件反查。
	for rows.Next() {
		var name, keys, where string
		var unique bool
		checkOK(t, rows.Scan(&name, &unique, &keys, &where))
		got[physicalKey5(name, keys, where, unique)] = true
	}
	checkOK(t, rows.Err())
	return got
}

// TestPER0005LookupKeys 根据作用域展开独立验收清单。
func TestPER0005LookupKeys(t *testing.T) {
	got := actualKeys5(t)
	for name, keys := range materialKeys5() {
		for _, key := range strings.Fields(keys) {
			prefix := "tenant_id,"
			// 临时块的对象键在整个企业唯一。
			if (name == "view_log" || name == "upload" || name == "part") && !strings.HasPrefix(key, "*") {
				prefix += "book_id,"
			}
			// 逐表对照完整键和条件。
			if strings.Contains(key, "!") {
				prefix = "!" + prefix
			}
			k := name + "/" + prefix + strings.TrimLeft(key, "*!")
			if !got[k] {
				t.Error("缺少或不匹配的资料索引", k)
			}
		}
	}
}

// physicalKey5 保持物理顺序，单列和组合键不混淆。
func physicalKey5(name, keys, where string, unique bool) string {
	// 真实唯一约束不能被普通索引替代。
	if unique {
		keys = "!" + keys
	}
	// 保留生效条件以防历史记录被过滤。
	if where != "" {
		keys += "?" + where
	}
	return name + "/" + keys
}
