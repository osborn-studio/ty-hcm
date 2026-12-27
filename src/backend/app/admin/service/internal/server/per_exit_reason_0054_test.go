// 核实人按单独的原因授权读取。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0054Reason 核实只读授权不含离职原因。
func TestPER0054Reason(t *testing.T) {
	a := replacementEnv0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	q := entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT")
	preview := a.checker.call(t, approvalPath+"preview", q, 200)
	out := approvalConfirm(t, a.checker, q)
	replay := a.checker.call(t, approvalPath+"change", q, 200)
	for _, r := range []object{preview, out, replay} {
		if r["termValue"] != "" && r["termValue"] != nil {
			t.Error("未获原因授权仍显示原因")
		}
	}
}

// TestPER0054ReasonMatrix 明确授予本次核实的原因字段后允许查看，撤回公司授权立即裁剪重放。
func TestPER0054ReasonMatrix(t *testing.T) {
	a := setupTermCatalog(t, verifyCatalog0054)
	c := prepareReplacement0054(t, approvedOriginal0054(t, a))
	seedMatrix12(t, a.approvalEnv, "co1")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(c.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 使用同一原命令复核当前授权。
	q := entryAction(c.ready, "VERIFY_EXIT_REPLACEMENT")
	if approvalConfirm(t, c.checker, q)["termValue"] != "contract-end" {
		t.Fatal("独立字段权限未生效")
	}
	(matrixRecord12{}).end(t, db, "co1")
	if c.checker.call(t, approvalPath+"change", q, 200)["termValue"] == "contract-end" {
		t.Fatal("回查绕过当前资料授权")
	}
}

// verifyCatalog0054 专门开放独立核实人的原因字段。
func verifyCatalog0054(items []object) []object {
	rows := replacementCatalog0054(items)
	for _, item := range rows {
		if item["id"] == "per.verify_exit_replacement" {
			item["profile"].(object)["fields"].(object)["exitReason"] = []string{"read"}
		}
	}
	return rows
}
