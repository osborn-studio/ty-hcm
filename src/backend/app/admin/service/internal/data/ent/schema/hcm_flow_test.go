// 审批、执行与审计的基本约束先行测试。
package schema

import (
	"entgo.io/ent/schema/field"
	"testing"
)

// TestHcmFlowTables 验证八张流程和回查表。
func TestHcmFlowTables(t *testing.T) {
	assertHcmTable(t, HcmFlowRule{}, "hcm_flow_rule", "id")
	assertHcmTable(t, HcmCase{}, "hcm_case", "id")
	assertHcmTable(t, HcmRevision{}, "hcm_revision", "id")
	assertHcmTable(t, HcmFileRef{}, "hcm_file_ref", "id")
	assertHcmTable(t, HcmTask{}, "hcm_task", "id")
	assertHcmTable(t, HcmExecution{}, "hcm_execution", "id")
	assertHcmTable(t, HcmCommand{}, "hcm_command", "id")
	assertHcmTable(t, HcmEvent{}, "hcm_event", "id")
}

// TestHcmFlowKeys 原单、修订、任务代次与执行号各自独立防重。
func TestHcmFlowKeys(t *testing.T) {
	assertHcmUnique(t, HcmFlowRule{}, "tenant_id", "book_id", "rule_key", "revision_no")
	assertHcmUnique(t, HcmCase{}, "tenant_id", "book_id", "business_code", "object_key")
	assertHcmUnique(t, HcmRevision{}, "tenant_id", "book_id", "case_id", "revision_no")
	assertHcmUnique(t, HcmRevision{}, "tenant_id", "book_id", "case_id", "id")
	assertHcmUnique(t, HcmTask{}, "tenant_id", "book_id", "revision_id", "step_no", "generation")
	assertHcmUnique(t, HcmExecution{}, "tenant_id", "book_id", "revision_id")
	assertHcmUnique(t, HcmExecution{}, "tenant_id", "book_id", "instruction_key")
	assertHcmField(t, HcmExecution{}, "terminate_command_id", field.TypeInt64)
	assertHcmField(t, HcmRevision{}, "snapshot", field.TypeJSON)
	assertHcmField(t, HcmEvent{}, "details", field.TypeJSON)
	assertHcmField(t, HcmCommand{}, "request_digest", field.TypeString)
}
