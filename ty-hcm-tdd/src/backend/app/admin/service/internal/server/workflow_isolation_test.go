package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
)

// TestWorkflowReturnAuthority 执行恢复资格不能代替异常退回授权。
func TestWorkflowReturnAuthority(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	p.removeWork(t, p.handlerID, "approve")
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "SUSPEND"))
	q := workStep(workInspect(t, p.checker, r), "EXCEPTION_RETURN")
	q["reason"] = "不能越权退回"
	p.checker.call(t, workflowRoot+"preview", q, 403)
}

// TestWorkflowDeniedAudit 敏感下载明确拒绝后只保留本企业最小审计。
func TestWorkflowDeniedAudit(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	p.removeWork(t, p.makerID, "download")
	p.owner.call(t, workflowRoot+"file", object{"caseId": r["caseId"]}, 403)
	events := p.db.Client.HcmEvent.Query().Where(hcmevent.EventCode("WF_DENIED")).AllX(viewer.NewSystemViewerContext(t.Context()))
	if len(events) < 2 {
		t.Fatal("拒绝未审计")
	}
	for _, v := range events {
		if v.TenantID != 1 || v.ActorKey == "" || strings.Contains(string(v.Details), "合成门店") {
			t.Fatal("拒绝审计越界")
		}
	}
}

// TestWorkflowDraftFormat 不允许把非法日期与无效类型当作缺少字段暂存。
func TestWorkflowDraftFormat(t *testing.T) {
	x := workScenario(t)
	catalog(t, x.fixture, "format")
	_, a := workAccount(t, x, "m1", "create")
	q := workDraft(x)
	org := q["form"].(object)["organization"].(object)
	org["kind"] = "UNREGISTERED"
	a.call(t, workflowRoot+"change", q, 400)
	org["kind"], org["effectiveOn"] = "STORE", "2026-02-30"
	a.call(t, workflowRoot+"change", q, 400)
	org["effectiveOn"] = ""
	r := a.call(t, workflowRoot+"change", q, 200)
	a.call(t, fmt.Sprint(workflowRoot, "detail?caseId=", r["caseId"]), nil, 200)
}
