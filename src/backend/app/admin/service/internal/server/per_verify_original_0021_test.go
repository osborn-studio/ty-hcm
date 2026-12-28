// 审批原件核看改由独立 HTTP 入口完成，仍要求真实展示回执后才可批准。
package server_test

import (
	"bytes"
	"encoding/base64"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// viewOriginal21 断言审批人取得同一份必看件并返回查阅键。
func (o *originals21) viewOriginal21(t *testing.T, q object) string {
	t.Helper()
	body := o.checker.call(t, verifyPath+"original/view", q, 200)
	raw, err := base64.StdEncoding.DecodeString(body["content"].(string))
	if err != nil || !bytes.Equal(raw, o.body) || body["mediaType"] != "image/png" || body["extension"] != "png" {
		t.Fatal("审批原件非当前合成件")
	}
	key, ok := body["readKey"].(string)
	if !ok || key == "" {
		t.Fatal("审批原件缺少查阅键")
	}
	return key
}

// TestPER0021OriginalsHTTP 完整下载与展示均经 HTTP，批准仍以核看记录为准。
func TestPER0021OriginalsHTTP(t *testing.T) {
	o := realOriginals21(t)
	out := o.submit(t)
	q := o.viewTarget()
	// 经办人不是审批人，不能借自己的原件取得审批核看凭据。
	o.reader.call(t, verifyPath+"original/view", q, 403)
	key := o.viewOriginal21(t, q)
	// 只有下载没有展示回执时不能批准。
	o.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	q["readKey"] = key
	o.checker.call(t, verifyPath+"original/shown", q, 200)
	// 同一查阅键不得重复登记，跨件键也不得推进。
	o.checker.call(t, verifyPath+"original/shown", q, 409)
	approvalConfirm(t, o.checker, approvalAction(out, "APPROVE"))
	if o.db.Client.HcmPerViewLog.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 3 {
		t.Fatal("审批核看须有授权、返回和展示三条记录")
	}
}

// TestPER0021OriginalsHTTPPhoto 换件后必须经 HTTP 重看，旧键不能用于新件。
func TestPER0021OriginalsHTTPPhoto(t *testing.T) {
	o := realOriginals21(t)
	out := o.submit(t)
	key := o.viewOriginal21(t, o.viewTarget())
	o.photo(t)
	q := o.viewTarget()
	q["readKey"] = key
	// 旧件已被替换，原查阅键不能登记到新件。
	o.checker.call(t, verifyPath+"original/shown", q, 409)
	next := o.viewOriginal21(t, o.viewTarget())
	q = o.viewTarget()
	q["readKey"] = next
	o.checker.call(t, verifyPath+"original/shown", q, 200)
	approvalConfirm(t, o.checker, approvalAction(out, "APPROVE"))
}
