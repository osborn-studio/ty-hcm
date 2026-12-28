// 入职代录、同名核对、原件审批与改期均使用当前登录账号的 HTTP 页面与回执。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// e2eProxyFill 先暂存明示字段，再经独立分块上传完成原件归单，签署后交本人。
func e2eProxyFill(t *testing.T, e *e2eCase) {
	t.Helper()
	values := e.x.person.details0037()
	q := object{"target": e.proxyTarget(t), "values": values, "updateMask": slices.Sorted(maps.Keys(values)), "requestId": rand.Text()}
	e.x.reader.call(t, verifyPath+"proxy/save", q, 200)
	e.photos = make(map[string]e2ePhoto)
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		e.photos[kind] = e.proxyPhoto(t, kind)
	}
	signed := object{"target": e.proxyTarget(t), "submit": true, "requestId": rand.Text()}
	e.x.reader.call(t, verifyPath+"proxy/save", signed, 200)
}

// proxyTarget 代录人每次读回本单真实版本，不能使用本人的登录或持久层定位。
func (e *e2eCase) proxyTarget(t *testing.T) object {
	t.Helper()
	page := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "PROXY"}, 200)
	require.Equal(t, "PROXY", page["mode"])
	require.Equal(t, "FILL", page["stage"])
	return page["target"].(object)
}

// proxyPhoto 由经办登录逐块传件，保留字节与末次回执，核验时逐件比对。
func (e *e2eCase) proxyPhoto(t *testing.T, kind string) e2ePhoto {
	t.Helper()
	raw := draftImage(t)
	q := object{"target": e.proxyTarget(t), "requestId": rand.Text(), "category": kind, "extension": "png",
		"sequence": 1, "edition": "1", "size": strconv.Itoa(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
	e.x.reader.call(t, verifyPath+"proxy/upload", selfPhase0037(q, "BEGIN"), 200)
	e.x.uploadParts0036(t, q, raw)
	got := e.x.reader.call(t, verifyPath+"proxy/upload", selfPhase0037(q, "ATTACH"), 200)
	require.NotEmpty(t, got["assetId"])
	require.Equal(t, "1", got["assetEdition"])
	return e2ePhoto{id: got["assetId"].(string), edition: got["assetEdition"].(string), body: raw}
}

// e2eNameReview 独立 HR 只按系统待办打开候选、看原件并确认异人。
func e2eNameReview(t *testing.T, e *e2eCase) {
	t.Helper()
	if e.namesake {
		own := e2eDesk(t, e.x.reader, "mine", e.caseID)
		e.x.reader.call(t, approvalPath+"preview", approvalAction(own, "SUBMIT"), 409)
		task := openSingleNameTask28(t, e.x)
		require.Len(t, task.Candidates, 1)
		require.NotEmpty(t, task.Originals)
		decideName28(t, e.x.checker, task)
	}
	page := nameTaskPage28(t, e.x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Empty(t, page.Items)
}

// e2eDesk 从本人工作台按原单号定位，兼容同名员工的另一张已办单。
func e2eDesk(t *testing.T, f *fixture, tab, id string) object {
	t.Helper()
	desk := f.call(t, approvalPath+"desk", object{"tab": tab}, 200)
	items, _ := desk["items"].([]any)
	for _, raw := range items {
		row := raw.(object)
		if row["caseId"] == id {
			row["revisionNo"] = fmt.Sprint(row["revision"])
			return row
		}
	}
	t.Fatalf("工作台 %s 未找到当前单 %s", tab, id)
	return nil
}

// e2eSubmitAndApprove 独立审批人从当前待办读取证件并审批。
func e2eSubmitAndApprove(t *testing.T, e *e2eCase) {
	t.Helper()
	own := e2eDesk(t, e.x.reader, "mine", e.caseID)
	sent := approvalConfirm(t, e.x.reader, approvalAction(own, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	e.approved = e.approveEntry(t, e.x.checker)
	require.Equal(t, "READY", e.approved["execution"])
}

// approveEntry 审批只展示当版证件，无权读取银行卡；查阅记录按本步单独提交。
func (e *e2eCase) approveEntry(t *testing.T, f *fixture) object {
	t.Helper()
	pending := e2eDesk(t, f, "pending", e.caseID)
	q := object{"caseId": e.caseID, "purpose": "APPROVAL"}
	e.x.reader.call(t, verifyPath+"read", q, 403)
	page := f.call(t, verifyPath+"read", q, 200)
	if e.mode == "PROXY" {
		require.Equal(t, "本人已确认", page["confirmation"])
		require.Equal(t, "OTHER", page["proxyReason"])
	}
	// 看过同名核对原件也不能替代审批步骤的实际展示。
	f.call(t, approvalPath+"preview", approvalAction(pending, "APPROVE"), 400)
	require.Len(t, page["originals"], 1)
	require.Empty(t, page["values"])
	file := taskFile36(t, page, false)
	require.Equal(t, e.photos["ID_BOTH"].id, file["assetId"])
	require.Equal(t, e.photos["ID_BOTH"].edition, file["edition"])
	require.NotEmpty(t, showTaskFile36(t, f, file, "original"))
	return approvalConfirm(t, f, approvalAction(pending, "APPROVE"))
}

// e2eReschedule 经办在到岗前提前一天，独立审批人批准本次改期，再读原单新指令代。
func e2eReschedule(t *testing.T, e *e2eCase) {
	t.Helper()
	day := e.x.firstDay
	require.NotEqual(t, e.day, day)
	q := object{"caseId": e.caseID, "revisionId": e.revision, "day": day, "requestId": rand.Text()}
	preview := e.x.reader.call(t, datePath41+"preview", q, 200)
	require.Equal(t, "PLAN", preview["action"])
	q["reason"] = "双方确认提前到岗"
	child := e.x.reader.call(t, datePath41+"submit", q, 200)
	require.NotEqual(t, e.caseID, child["caseId"])
	// 子单审批不改原单批准，报到仍按原单号发起。
	pending := dateDeskItem41(t, e.x, child)
	approvalConfirm(t, e.x.checker, approvalAction(pending, "APPROVE"))
	out := e.x.reader.call(t, datePath41+"read", object{"caseId": e.caseID, "requestId": q["requestId"]}, 200)
	require.Equal(t, "APPLIED", out["state"])
	require.Equal(t, "2", out["generation"])
	e.day = day
}
