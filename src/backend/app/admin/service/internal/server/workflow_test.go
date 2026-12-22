package server_test

import (
	"testing"
)

// workflowRoot 只使用企业整合装配，不改变旧入口。
const workflowRoot = "enterprise-workflow/"

// TestWorkflowAuthentication 所有工作台操作均须在合法会话中重新校验。
func TestWorkflowAuthentication(t *testing.T) {
	f := bookFixture(t)
	for _, path := range []string{"desk", "rules", "detail?caseId=1", "events?caseId=1"} {
		f.call(t, workflowRoot+path, nil, 401)
	}
	for _, path := range []string{"save-rule", "change", "preview", "file"} {
		f.call(t, workflowRoot+path, object{}, 401)
	}
}

// TestWorkflowManagement 管理资格不能使管理员自动成为经办人、审批人或审计人员。
func TestWorkflowManagement(t *testing.T) {
	f := templateFixture(t)
	desk := f.call(t, workflowRoot+"desk", nil, 200)
	if sizeOf(desk["items"]) != 0 || sizeOf(desk["forms"]) != 0 {
		t.Fatal("管理权限被当作业务权限")
	}
	f.call(t, workflowRoot+"rules", nil, 200)
	f.call(t, workflowRoot+"detail?caseId=1", nil, 403)
	f.call(t, workflowRoot+"file", object{"revisionId": "1"}, 403)
}
