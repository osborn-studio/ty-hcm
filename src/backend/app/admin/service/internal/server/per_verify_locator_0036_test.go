// 三个独立登录只凭各自待办和核验回读交接，不读取资产表或上传者回执。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0036TaskOriginals 员工填报后，经办和审批人分别从待办读件，审批人看不到卡。
func TestPER0036TaskOriginals(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	_, self := x.selfOpen0035(t, x.register0037(t))
	employeeSubmit36(t, x, self)
	own := taskEntry36(t, x.reader, "mine")
	id := own["caseId"].(string)
	q := object{"caseId": id, "purpose": "VERIFY"}
	current := x.reader.call(t, verifyPath+"read", q, 200)
	require.Len(t, current["originals"], 2)
	require.Equal(t, x.person.Card, current["values"].(object)["bank.number"])
	require.Equal(t, x.person.Identity, current["values"].(object)["identity.number"])
	// 从同一页面逐项读取本代项目，使用每次核验回执的最新定位。
	verifyPage36(t, x.reader, current)
	approvalConfirm(t, x.reader, approvalAction(own, "SUBMIT"))
	pending := taskEntry36(t, x.checker, "pending")
	require.Equal(t, id, pending["caseId"])
	approvePage36(t, x, pending)
}

// employeeSubmit36 除开户登录夹具外，三方请求只取各自页面的单号、版次和件号。
func employeeSubmit36(t *testing.T, x *formal0037, self *fixture) {
	t.Helper()
	id := taskEntry36(t, x.reader, "mine")["caseId"]
	values := x.person.details0037()
	save := selfPageTarget36(t, self, id)
	mask := []string{}
	for k := range values {
		mask = append(mask, k)
	}
	save["values"], save["mask"] = values, mask
	self.call(t, "my-entry/save", save, 200)
	employeePhotos36(t, self, id)
	declare := selfPageTarget36(t, self, id)
	declare["truth"] = true
	self.call(t, "my-entry/declare", declare, 200)
}

// employeePhotos36 本人独立取得每个原件槽位的上传定位。
func employeePhotos36(t *testing.T, self *fixture, id any) {
	t.Helper()
	// 新稿首次按槽位传件，只用页面返回的版本，归件回执不得传给经办。
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		raw := draftImage(t)
		base := selfPageTarget36(t, self, id)
		base["category"], base["sequence"], base["extension"], base["edition"] = kind, 1, "png", "1"
		base["digest"], base["size"] = fmt.Sprintf("%x", sha256.Sum256(raw)), strconv.Itoa(len(raw))
		self.call(t, "my-entry/photo", selfPhase0037(base, "BEGIN"), 200)
		selfPhotoParts0037(t, self, base, raw)
		self.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
	}
}

// selfPageTarget36 本人只按本次回读版本写入。
func selfPageTarget36(t *testing.T, self *fixture, id any) object {
	t.Helper()
	view := self.call(t, selfRead0037Path, object{"caseId": id}, 200)
	return object{"caseId": id, "revision": view["revision"], "epoch": view["epoch"], "version": view["version"], "requestId": rand.Text()}
}

// taskEntry36 工作台修订号按办理请求的十进制格式提交。
func taskEntry36(t *testing.T, user *fixture, tab string) object {
	t.Helper()
	desk := user.call(t, approvalPath+"desk", object{"tab": tab}, 200)
	require.Len(t, desk["items"], 1)
	row := desk["items"].([]any)[0].(object)
	row["revisionNo"] = fmt.Sprint(row["revision"])
	return row
}

// verifyPage36 只从核验页面取得逐项代次和原件位置。
func verifyPage36(t *testing.T, user *fixture, page object) {
	t.Helper()
	target := page["target"].(object)
	require.Len(t, page["items"], 10)
	for _, entry := range page["items"].([]any) {
		row := entry.(object)
		key := row["item"].(string)
		req := itemRequest36(target, key, int32(row["generation"].(float64)))
		req["explanation"] = "已与本人核对合成资料"
		// 电话只提供核实说明，照片项还要提交刚确认展示的凭据。
		if key != "phone" {
			file := taskFile36(t, page, strings.HasPrefix(key, "bank."))
			req["readKey"] = showTaskFile36(t, user, file, "material")
		}
		holderDefaults36(req, key)
		target = user.call(t, verifyPath+"item/verify", req, 200)["target"].(object)
	}
}

// taskFile36 本例用正反面合件，独立选择证件或银行卡。
func taskFile36(t *testing.T, page object, card bool) object {
	t.Helper()
	for _, f := range page["originals"].([]any) {
		file := f.(object)
		if (file["category"] == "BANK_CARD") == card {
			return object{"caseId": page["target"].(object)["caseId"], "assetId": file["assetId"], "edition": file["edition"]}
		}
	}
	t.Fatal("核验回读缺当前件")
	return nil
}

// showTaskFile36 展示和回执各按当前登录及其办理用途单独办理。
func showTaskFile36(t *testing.T, user *fixture, file object, kind string) string {
	t.Helper()
	view := user.call(t, verifyPath+kind+"/view", file, 200)
	require.NotEmpty(t, view["content"])
	file["readKey"] = view["readKey"]
	user.call(t, verifyPath+kind+"/shown", file, 200)
	return view["readKey"].(string)
}

// approvePage36 原经办不能借审批用途取件，关闭待办后原审批人也失去本次定位。
func approvePage36(t *testing.T, x *formal0037, pending object) {
	t.Helper()
	req := object{"caseId": pending["caseId"], "purpose": "APPROVAL"}
	x.reader.call(t, verifyPath+"read", req, 403)
	page := x.checker.call(t, verifyPath+"read", req, 200)
	require.Len(t, page["originals"], 1)
	require.Empty(t, page["values"])
	file := taskFile36(t, page, false)
	showTaskFile36(t, x.checker, file, "original")
	approvalConfirm(t, x.checker, approvalAction(pending, "APPROVE"))
	x.checker.call(t, verifyPath+"read", req, 403)
}
