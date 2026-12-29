// 页面入职草稿走真实 HTTP 和隔离库，检验密封、并发及复用原单。
package server_test

import (
	"crypto/rand"
	"fmt"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// 页面草稿动作均由固定路由确定。
const pageDraftPath = "enterprise-personnel/drafts/entry/"

// pageDraftInput 只选公司、门店即可先存，尚无账号或已核材料。
func pageDraftInput() object {
	return object{"requestId": rand.Text(), "content": object{"terms": object{"company": "co1", "store": "4001"}}}
}

// TestPERPage0002DraftSave 缺项存稿，旧页写入被拒，保存不影响实际用工。
func TestPERPage0002DraftSave(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	users, seats, locks := db.User.Query().CountX(ctx), db.HcmPerSeat.Query().CountX(ctx), db.HcmPerExclusion.Query().CountX(ctx)
	// 不要求工号或账号，重复点击保持同一张单。
	q := pageDraftInput()
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	require.Equal(t, got, x.reader.call(t, pageDraftPath+"create", q, 200))
	require.Regexp(t, "^[1-9][0-9]+$", got["registration"])
	x.checkDraftSave(t, got, q)
	// 草稿阶段完全不占人、岗或账号。
	require.Equal(t, users, db.User.Query().CountX(ctx))
	require.Equal(t, seats, db.HcmPerSeat.Query().CountX(ctx))
	require.Equal(t, locks, db.HcmPerExclusion.Query().CountX(ctx))
}

// checkDraftSave 旧版提交即使换请求号也不能覆盖新版。
func (x *formal0037) checkDraftSave(t *testing.T, got, q object) {
	content := q["content"].(object)
	content["name"] = "合成草稿姓名"
	content["terms"].(object)["amount"] = "6342.75"
	x.reader.call(t, pageDraftPath+"create", q, 409)
	q["target"], q["requestId"] = got["target"], rand.Text()
	newer := x.reader.call(t, pageDraftPath+"save", q, 200)
	require.Equal(t, newer, x.reader.call(t, pageDraftPath+"save", q, 200))
	// 用旧版本覆盖时必须提示重新核对。
	q["requestId"] = rand.Text()
	conflict := x.reader.call(t, pageDraftPath+"save", q, 409)
	require.Contains(t, conflict["message"], "核对")
	read := x.reader.call(t, pageDraftPath+"read", object{"target": got["target"]}, 200)
	require.Equal(t, newer, read)
	require.Equal(t, content, read["content"])
	x.checkPageSealed(t)
}

// checkPageSealed 验证明文不进修订、办理稿或普通审计。
func (x *formal0037) checkPageSealed(t *testing.T) {
	db, c := x.db.Client, x.ctx
	doc := db.HcmPerDocket.Query().Where(hcmperdocket.Stage("DRAFT")).OnlyX(c)
	row := db.HcmRevision.GetX(c, doc.RevisionID)
	require.True(t, db.HcmPerSecret.Query().ExistX(c))
	// 摘要和引用之外的内容不能泄露。
	raw := fmt.Sprintf("%s%s%v%v", row.Payload, doc.Form, db.HcmCommand.Query().AllX(c), db.HcmEvent.Query().AllX(c))
	require.NotContains(t, raw, "合成草稿姓名")
	require.NotContains(t, raw, "6342.75")
}

// TestPERPage0002DraftIssue 接续正式发起并验证重复提交和发起后禁删。
func TestPERPage0002DraftIssue(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	q := pageDraftInput()
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	issue := issueBody34(x, got["registration"].(string))
	issue["draft"] = got["target"]
	out := x.reader.call(t, issuePath, issue, 200)
	require.Equal(t, got["caseId"], out["caseId"])
	require.Equal(t, "FILL", out["state"])
	require.Equal(t, out, x.reader.call(t, issuePath, issue, 200))
	// 发起后不能再保存或删稿。
	q["target"], q["requestId"] = got["target"], rand.Text()
	x.reader.call(t, pageDraftPath+"save", q, 409)
	x.reader.call(t, "enterprise-personnel/drafts/void", draftVoidBody(got), 409)
}

// draftVoidBody 作废沿用原有确认路由。
func draftVoidBody(got object) object {
	q := maps.Clone(got["target"].(object))
	q["requestId"], q["confirm"] = rand.Text(), true
	return q
}

// TestPERPage0002DraftVoid 跨店拒绝，删除草稿不能再读或正式发起。
func TestPERPage0002DraftVoid(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	q := pageDraftInput()
	terms := q["content"].(object)["terms"].(object)
	terms["store"] = "4999"
	x.reader.call(t, pageDraftPath+"create", q, 403)
	terms["store"] = "4001"
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	// 删除幂等，已删除的正文不再供页面使用。
	v := draftVoidBody(got)
	out := x.reader.call(t, "enterprise-personnel/drafts/void", v, 200)
	require.Equal(t, "VOID", out["state"])
	require.Equal(t, out, x.reader.call(t, "enterprise-personnel/drafts/void", v, 200))
	x.reader.call(t, pageDraftPath+"read", object{"target": got["target"]}, 409)
	issue := issueBody34(x, got["registration"].(string))
	issue["draft"] = got["target"]
	x.reader.call(t, issuePath, issue, 409)
}
