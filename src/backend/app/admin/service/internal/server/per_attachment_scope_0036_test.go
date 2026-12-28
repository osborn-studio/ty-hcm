// 混合附件走正式入职装配，归档和访问均按受限资料处理。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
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
