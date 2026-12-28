// 整件照片的每页都必须有本单当前版本的展示记录。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0036VerifyPages 证件只看一面或另一面未完成展示均拒绝，补全两页才可核验。
func TestPER0036VerifyPages(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	front := v.attach0035(t, "ID_FRONT", 1)
	back := v.attach0035(t, "ID_BACK", 1)
	q.Form.Proof = per.OriginalSet{Document: "ID", Files: []per.Original{front, back}}
	ensure(t, v.capture0035(q))
	ensureOffer36(t, v.originals21)
	// 前页展示，后页只传送不回执。
	req := itemRequest36(itemTarget36(t, v.originals21), "identity.photo", 1)
	req["readKey"] = viewKeyForAsset36(t, v.originals21, front.ID, front.Edition)
	v.file = back
	target := v.viewTarget()
	key := v.reader.call(t, verifyPath+"material/view", target, 200)["readKey"].(string)
	v.reader.call(t, verifyPath+"item/verify", req, 409)
	v.shown36(t, target, key, 200)
	v.reader.call(t, verifyPath+"item/verify", req, 200)
}
