// 代录正式入口从 HTTP 完成切换、保存、重放和版本核对，不手插代录记录。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
)

// verifyTarget0036 从实际原单生成页面版本，编号全部使用十进制字符串。
func verifyTarget0036(version, epoch, revision, caseID int64) object {
	return object{"caseId": fmt.Sprint(caseID), "revisionId": fmt.Sprint(revision), "version": fmt.Sprint(version), "fillEpoch": fmt.Sprint(epoch)}
}

// TestPER0036ProxyHTTP 切换原因不可改，代录保存保留代录人并由统一命令回读。
func TestPER0036ProxyHTTP(t *testing.T) {
	x := startFormal0037(t)
	doc := x.register0037(t)
	target := verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID)
	switchRequest := object{"target": target, "requestId": "proxy-switch-http", "proxy": true, "reason": object{"kind": "NO_COMPUTER"}}
	x.reader.call(t, verifyPath+"proxy/switch", switchRequest, 200)
	doc = x.db.Client.HcmPerDocket.GetX(x.ctx, doc.ID)
	if doc.FillMode != "PROXY" || doc.WriterRef == nil {
		t.Fatal("代录切换未生效")
	}
	checkProxyStamp0036(t, doc.Form, doc.OwnerBindingID)
	x.replaySave0036(t, verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID))
}

// checkProxyStamp0036 从归档内容检查经办与时间。
func checkProxyStamp0036(t *testing.T, form []byte, binding int64) {
	t.Helper()
	var content struct {
		Reason  int64  `json:"reason,string"`
		ProxyBy int64  `json:"proxyBy,string"`
		ProxyAt string `json:"proxyAt"`
	}
	if err := json.Unmarshal(form, &content); err != nil {
		t.Fatal(err)
	}
	if content.Reason <= 0 || content.ProxyBy != binding || content.ProxyAt == "" {
		t.Fatal("代录原因、代录人或时间缺失")
	}
}

// replaySave0036 相同请求回读，内容变化必须拒绝。
func (x *formal0037) replaySave0036(t *testing.T, target object) {
	t.Helper()
	saveRequest := object{"target": target, "requestId": "proxy-save-http",
		"updateMask": []string{"name"}, "values": object{"name": "合成代录姓名"}}
	x.reader.call(t, verifyPath+"proxy/save", saveRequest, 200)
	before := x.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey("proxy-save-http")).CountX(x.ctx)
	x.reader.call(t, verifyPath+"proxy/save", saveRequest, 200)
	after := x.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey("proxy-save-http")).CountX(x.ctx)
	if before != 1 || after != before {
		t.Fatal("同一请求被重复办理")
	}
	saveRequest["values"] = object{"name": "另一姓名"}
	x.reader.call(t, verifyPath+"proxy/save", saveRequest, 409)
}
