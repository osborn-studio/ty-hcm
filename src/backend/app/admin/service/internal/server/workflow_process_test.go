package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// workPair 通过两个独立登录办理同一原单。
type workPair struct {
	*orgFixture
	owner     *fixture // 原经办人
	checker   *fixture // 独立审批人
	makerID   any      // 授权目标
	handlerID any      // 审批账号
}

// workSetup 组织表单的材料只使用隔离文本样本。
func workSetup(t *testing.T) *workPair {
	t.Helper()
	x := workScenario(t)
	catalog(t, x.fixture, "work")
	workProof(t)
	first, a := workAccount(t, x, "m1", "create", "submit", "withdraw", "download")
	second, b := workAccount(t, x, "m2", "approve", "return", "audit", "recover")
	target := object{"mode": "PERSON", "personKey": "m2"}
	x.call(t, workflowRoot+"save-rule", workRuleRequest(t, x, target), 200)
	return &workPair{orgFixture: x, owner: a, checker: b, makerID: first, handlerID: second}
}

// workProof 登记一份新增门店的合成核准材料，编号 117。
func workProof(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proof.json")
	data := []byte(`[{"tenant":1,"book":1,"id":117,"object":"brand","version":"1","business":"CREATE","title":"合成材料","text":"合成门店开业证明"}]`)
	ensure(t, os.WriteFile(path, data, 0600))
	t.Setenv("PLAT_FLOW_SOURCE_FILE", path)
}

// workConfirm 预览后原样提交。
func workConfirm(t *testing.T, f *fixture, q object) object {
	t.Helper()
	p := f.call(t, workflowRoot+"preview", q, 200)
	if sizeOf(p["missing"]) != 0 || p["issue"] != "" && p["issue"] != nil {
		t.Fatalf("预览有误 %v", p)
	}
	q["proof"] = p["proof"]
	return f.call(t, workflowRoot+"change", q, 200)
}

// workInspect 按实际回读版本操作。
func workInspect(t *testing.T, f *fixture, r object) object {
	t.Helper()
	return f.call(t, fmt.Sprint(workflowRoot, "detail?caseId=", r["caseId"]), nil, 200)["item"].(object)
}

// workStep 绑定当前待办代次和执行版本。
func workStep(r object, act string) object {
	q := workAction(r, act)
	q["generation"], q["executionVersion"] = r["generation"], r["executionVersion"]
	return q
}

// submit 同时校验重复请求与原附件下载。
func (p *workPair) submit(t *testing.T) object {
	t.Helper()
	q := workDraft(p.orgFixture)
	q["form"].(object)["evidenceId"] = "117"
	draft := p.owner.call(t, workflowRoot+"change", q, 200)
	submit := workAction(draft, "SUBMIT")
	r := workConfirm(t, p.owner, submit)
	if r["state"] != "PENDING" || r["acceptNo"] == "" || r["acceptNo"] != p.owner.call(t, workflowRoot+"change", submit, 200)["acceptNo"] {
		t.Fatal("受理不唯一", r)
	}
	file := object{"caseId": r["caseId"]}
	p.checker.call(t, workflowRoot+"file", file, 403)
	download := p.owner.call(t, workflowRoot+"file", file, 200)
	b, err := base64.StdEncoding.DecodeString(download["content"].(string))
	ensure(t, err)
	if string(b) != "合成门店开业证明" {
		t.Fatal("附件原文不符")
	}
	return r
}

// approve 审批完成不能提前写入 Holo 树。
func (p *workPair) approve(t *testing.T, r object) object {
	t.Helper()
	row := workInspect(t, p.checker, r)
	if row["pending"] != true || p.checker.call(t, workflowRoot+"desk", nil, 200)["pending"] != "1" {
		t.Fatal("错派待办", row)
	}
	q := workStep(row, "APPROVE")
	p.owner.call(t, workflowRoot+"change", q, 403)
	result := workConfirm(t, p.checker, q)
	if result["state"] != "APPROVED" || result["execution"] != "READY" {
		t.Fatal("审批状态错误", result)
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 3)
	return workInspect(t, p.owner, r)
}

// TestWorkflowProcess 完整执行后重放不重建组织，回查不含材料正文。
func TestWorkflowProcess(t *testing.T) {
	p := workSetup(t)
	approved := p.approve(t, p.submit(t))
	q := workStep(approved, "DISPATCH")
	r := workConfirm(t, p.owner, q)
	if r["execution"] != "APPLIED" || r["resultRef"] == "" {
		t.Fatal("Holo 未生效", r)
	}
	if p.owner.call(t, workflowRoot+"change", q, 200)["resultRef"] != r["resultRef"] {
		t.Fatal("重复执行")
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 4)
	url := fmt.Sprint(workflowRoot, "events?caseId=", r["caseId"], "&requestKey=", q["requestKey"])
	events := p.checker.call(t, url, nil, 200)
	if sizeOf(events["items"]) != 2 || strings.Contains(fmt.Sprint(events), "开业证明") {
		t.Fatal("事件回查错误", events)
	}
	p.owner.call(t, url, nil, 403)
	if p.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("执行指令重复")
	}
}

// TestWorkflowRevisions 退回后不覆盖原受理内容且旧预览不可用于新代次。
func TestWorkflowRevisions(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	row := workInspect(t, p.checker, r)
	old := workStep(row, "APPROVE")
	old["proof"] = p.checker.call(t, workflowRoot+"preview", old, 200)["proof"]
	back := workStep(row, "RETURN")
	back["reason"] = "补齐依据"
	workConfirm(t, p.checker, back)
	next := workConfirm(t, p.owner, workStep(workInspect(t, p.owner, r), "REVISE"))
	if fmt.Sprint(next["revision"]) != "2" {
		t.Fatal("未产生新修订", next)
	}
	workConfirm(t, p.owner, workAction(next, "SUBMIT"))
	old["revision"], old["requestKey"] = next["revision"], rand.Text()
	p.checker.call(t, workflowRoot+"change", old, 409)
	history := p.owner.call(t, fmt.Sprint(workflowRoot, "detail?caseId=", r["caseId"], "&revision=1"), nil, 200)
	if history["item"].(object)["state"] != "RETURNED" || sizeOf(history["history"]) != 2 {
		t.Fatal("历史修订丢失")
	}
}
