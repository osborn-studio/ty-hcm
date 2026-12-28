// 混合附件走正式入职装配，归档和访问均按受限资料处理。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// attachmentTarget36 仅携带页面可见的原件定位，不提供类别或权限。
func attachmentTarget36(v *intake0035, f per.Original) object {
	return object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(f.ID), "edition": fmt.Sprint(f.Edition)}
}

// TestPER0036AttachmentExpiry 到期即封闭原件，新查阅和旧查阅键均不能继续。
func TestPER0036AttachmentExpiry(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	// 两件都要先实际取回，以免把始终拒绝误当作到期保护。
	first := v.reader.call(t, verifyPath+"material/view", attachmentTarget36(v, reg), 200)
	second := v.reader.call(t, verifyPath+"material/view", attachmentTarget36(v, mat), 200)
	n := v.db.Client.HcmPerRetention.Update().Where(hcmperretention.SecretIDIn(reg.Secret, mat.Secret)).
		SetDueAt(time.Now().UTC()).AddVersion(1).SaveX(v.ctx)
	if n != 2 {
		t.Fatal("两类附件用途未同时到期")
	}
	// 原件仍在库中，读取和签回不得等待清除任务。
	for file, body := range map[per.Original]object{reg: first, mat: second} {
		q := attachmentTarget36(v, file)
		v.reader.call(t, verifyPath+"material/view", q, 503)
		v.shown36(t, q, body["readKey"].(string), 409)
	}
}

// attachmentGrant36 只调整本例的核验动作，其余角色和授权原样保留。
func attachmentGrant36(t *testing.T, v *intake0035, missing string) {
	t.Helper()
	catalogs := payrollCatalogs(t)
	fields := attachmentPolicy36(t, catalogs)
	fields["salary"] = []string{"read"}
	if missing != "" {
		require.Contains(t, fields, missing)
		delete(fields, missing)
	}
	// 目录和直授同步改变，验证实际缺项而非授权版本失配。
	raw, err := json.Marshal(fields)
	ensure(t, err)
	n := v.db.Client.HcmDirectGrant.Update().Where(hcmdirectgrant.ItemID("per.verify")).SetFieldPolicy(raw).SaveX(v.ctx)
	require.Equal(t, 1, n)
	publishPayrollCatalog(t, catalogs)
}

// attachmentPolicy36 取当前门店核验资料清单，保留其他用途不变。
func attachmentPolicy36(t *testing.T, catalogs []scopecatalog.Catalog) map[string][]string {
	t.Helper()
	for _, c := range catalogs {
		for _, it := range c.Items {
			if it.ID == "per.verify" {
				return it.Profile.Fields
			}
		}
	}
	t.Fatal("缺少核验授权")
	return nil
}

// TestPER0036AttachmentRights 每次只撤一项，当前经办也不得取得任一种原件或补签展示。
func TestPER0036AttachmentRights(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	req := attachmentTarget36(v, reg)
	key := v.reader.call(t, verifyPath+"material/view", req, 200)["readKey"].(string)
	// 同一材料同一单据从完整权限逐项撤回，子用例退出时恢复独立目录。
	for _, field := range []string{"identity.kind", "identity.number", "identity.photo", "bank.name",
		"bank.number", "bank.holder", "bank.photo", "salary", "registration", "materials"} {
		t.Run(field, func(t *testing.T) {
			attachmentGrant36(t, v, field)
			denyAttachments36(t, v, reg, mat)
			v.shown36(t, attachmentTarget36(v, reg), key, 403)
		})
	}
	// 没有一次被拒绝的展示可作为核验依据。
	require.Equal(t, 2, v.db.Client.HcmPerViewLog.Query().CountX(v.ctx))
}

// denyAttachments36 两个入口均不得给出缺失资料、原件内容或可用定位。
func denyAttachments36(t *testing.T, v *intake0035, reg, mat per.Original) {
	t.Helper()
	for _, file := range []per.Original{reg, mat} {
		denied := v.reader.call(t, verifyPath+"material/view", attachmentTarget36(v, file), 403)
		require.Equal(t, "PER_FORBIDDEN", denied["reason"])
		require.Equal(t, "当前账套无此权限", denied["message"])
		require.Empty(t, denied["content"])
		require.Empty(t, denied["readKey"])
	}
	// 核验页也不投影未授权的原件位置。
	page := v.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "VERIFY"}, 200)
	for _, f := range page["originals"].([]any) {
		require.NotContains(t, []string{"ENTRY_FORM", "OTHER"}, f.(object)["category"])
	}
}

// TestPER0036AttachmentApproval 审批只看材料核验结果，核看证件后仍能批准。
func TestPER0036AttachmentApproval(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	verifyAllItems36(t, v)
	verifyMaterialItem36(t, v, "registration", reg)
	verifyMaterialItem36(t, v, "materials", mat)
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	// 仅有审批任务时，经办和审批两个取件入口都不能返回附件。
	t.Run("原件", func(t *testing.T) {
		for _, file := range []per.Original{reg, mat} {
			q := attachmentTarget36(v, file)
			v.checker.call(t, verifyPath+"material/view", q, 403)
			v.checker.call(t, verifyPath+"original/view", q, 403)
		}
	})
	page := v.checker.call(t, verifyPath+"read", object{"caseId": sent["caseId"], "purpose": "APPROVAL"}, 200)
	assertApprovalMaterials36(t, page)
	showTaskFile36(t, v.checker, taskFile36(t, page, false), "original")
	require.Equal(t, "APPROVED", approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))["state"])
}

// assertApprovalMaterials36 不交付代次、人工说明、原件定位或核验时间等明细。
func assertApprovalMaterials36(t *testing.T, page object) {
	t.Helper()
	require.Empty(t, page["values"])
	require.Len(t, page["originals"], 1)
	require.Equal(t, "ID_BOTH", page["originals"].([]any)[0].(object)["category"])
	require.Len(t, page["items"], 2)
	// 每项只展示已核验状态。
	for i, key := range []string{"registration", "materials"} {
		item := page["items"].([]any)[i].(object)
		require.Equal(t, key, item["item"])
		require.Equal(t, "PASSED", item["state"])
		for _, hidden := range []string{"generation", "manual", "verdict", "explanation", "decidedAt"} {
			require.Empty(t, item[hidden])
		}
	}
}

// TestPER0036AttachmentFieldSet 服务端归单固定所有资料用途，缺少任一依据不得按普通附件交付。
func TestPER0036AttachmentFieldSet(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	// 两类附件来自独立的正式上传，用归单后的真实记录验证分类。
	fields := checkAttachmentFields36(t, v, reg)
	checkAttachmentFields36(t, v, mat)
	target := attachmentTarget36(v, reg)
	key := v.reader.call(t, verifyPath+"material/view", target, 200)["readKey"].(string)
	// 只改分类依据，不改变版次。锁内必须重查，旧键和新查阅均应失败。
	delete(fields, "salary")
	raw, err := json.Marshal(fields)
	ensure(t, err)
	v.db.Client.HcmPerAsset.UpdateOneID(reg.ID).SetFieldSet(raw).ExecX(v.ctx)
	v.reader.call(t, verifyPath+"material/view", target, 503)
	v.shown36(t, target, key, 409)
	require.Equal(t, 2, v.db.Client.HcmPerViewLog.Query().CountX(v.ctx))
}

// checkAttachmentFields36 独立列出期望用途，避免用生产归类反过来校验自身。
func checkAttachmentFields36(t *testing.T, v *intake0035, file per.Original) map[string]string {
	t.Helper()
	var got map[string]string
	ensure(t, json.Unmarshal(v.db.Client.HcmPerAsset.GetX(v.ctx, file.ID).FieldSet, &got))
	// 证件和卡的原文、图片及混合附件分别核对。
	require.Equal(t, map[string]string{
		"category": file.Category, "extension": "png",
		"identity.kind": "read", "identity.number": "read", "identity.photo": "original",
		"bank.name": "read", "bank.number": "read", "bank.holder": "read", "bank.photo": "original",
		"salary": "read", "registration": "original", "materials": "original",
	}, got)
	return got
}
