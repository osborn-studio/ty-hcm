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
