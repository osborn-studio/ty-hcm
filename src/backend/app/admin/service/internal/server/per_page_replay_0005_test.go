// 断网重发必须返回同一受理结果，并拒绝同号异义。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"strconv"
	"testing"
)

// TestPERPage0005DraftReplay 发单后补收首次建稿回执不重开草稿。
func TestPERPage0005DraftReplay(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	q := pageDraftInput()
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	require.Equal(t, got, x.reader.call(t, pageDraftPath+"create", q, 200))
	issue := issueBody34(x, got["registration"].(string))
	issue["draft"] = got["target"]
	sent := x.reader.call(t, issuePath, issue, 200)
	require.Equal(t, got["caseId"], sent["caseId"])
	require.Equal(t, sent, x.reader.call(t, issuePath, issue, 200))
	// 仅同一身份、同一请求和同一正文可重放。
	require.Equal(t, got, x.reader.call(t, pageDraftPath+"create", q, 200))
	q["content"].(object)["name"] = "另一名合成人"
	x.reader.call(t, pageDraftPath+"create", q, 409)
}

// TestPERPage0005ReopenReplay 同一请求重开不得重复创建单据。
func TestPERPage0005ReopenReplay(t *testing.T) {
	x := startFormal0037(t)
	row := x.register0037(t)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: row}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	x.cancelDraft43(t, row)
	q := reissueRequest43(x.db.Client.HcmPerDocket.GetX(x.ctx, row.ID))
	got := x.reader.call(t, reissuePath43, q, 200)
	require.NotEmpty(t, got["newCaseId"])
	n := x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	require.Equal(t, got, x.reader.call(t, reissuePath43, q, 200))
	require.Equal(t, n, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
}

// TestPERPage0005ProxyReplay 同一件回执始终指向原版本，换格式不得冒充旧请求。
func TestPERPage0005ProxyReplay(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	raw := draftImage(t)
	q := object{"target": e.proxyTarget(t), "requestId": rand.Text(), "category": "BANK_CARD", "extension": "png", "sequence": 1, "edition": "1", "size": strconv.Itoa(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
	path := verifyPath + "proxy/upload"
	first := e.x.reader.call(t, path, selfPhase0037(q, "BEGIN"), 200)
	require.Equal(t, first, e.x.reader.call(t, path, selfPhase0037(q, "BEGIN"), 200))
	e.x.uploadParts0036(t, q, raw)
	got := e.x.reader.call(t, path, selfPhase0037(q, "ATTACH"), 200)
	require.NotEmpty(t, got["assetId"])
	// 归单重试不升版。
	require.Equal(t, got, e.x.reader.call(t, path, selfPhase0037(q, "ATTACH"), 200))
	q["extension"] = "jpg"
	require.NotContains(t, e.x.reader.call(t, path, selfPhase0037(q, "ATTACH"), 409), "assetId")
}
