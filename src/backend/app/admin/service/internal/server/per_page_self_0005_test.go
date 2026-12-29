// 本人页只查本单当前件，选交项和必交项执行相同验收。
package server_test

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005Self 核对材料类别、当前版、本人提示和受控查阅。
func TestPERPage0005Self(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	for _, kind := range []string{"ENTRY_FORM", "OTHER"} {
		e.photos[kind] = e.uploadSelf(t, f, kind)
	}
	page := e.selfView(t, f)
	require.Len(t, page["materials"], 4)
	require.NotContains(t, page, "recognizedValues")
	require.Equal(t, "不可用", page["hints"].(object)["bank.number"])
	// 选交件与照片都能回查，提示不拦提交。
	for _, raw := range page["materials"].([]any) {
		file := raw.(object)
		require.Equal(t, float64(1), file["sequence"])
		require.Equal(t, "SUBMITTED", file["status"])
		require.Equal(t, "1", file["edition"])
		checkSelfPhoto0005(t, f, page, e.photos[file["category"].(string)])
	}
	e.declareSelf(t, f)
}

// checkSelfPhoto0005 只用本次取件键回执，不允许跨单借用。
func checkSelfPhoto0005(t *testing.T, f *fixture, page object, photo e2ePhoto) {
	q := e2eTarget(page)
	q["assetId"], q["edition"] = photo.id, photo.edition
	got := f.call(t, "my-entry/photo", selfPhase0037(q, "VIEW"), 200)
	require.Equal(t, base64.StdEncoding.EncodeToString(photo.body), got["content"])
	require.NotEmpty(t, got["readKey"])
	q["readKey"] = got["readKey"]
	require.Equal(t, "VIEWED", f.call(t, "my-entry/photo", selfPhase0037(q, "SHOWN"), 200)["state"])
	delete(q, "readKey")
	q["assetId"] = "999999999"
	require.NotContains(t, f.call(t, "my-entry/photo", selfPhase0037(q, "VIEW"), 403), "content")
	q["caseId"], q["assetId"] = "999999999", photo.id
	require.NotContains(t, f.call(t, "my-entry/photo", selfPhase0037(q, "VIEW"), 404), "content")
}

// TestPERPage0005ProxySelf 仅投影本人确认和异议处置，不暴露内部说明。
func TestPERPage0005ProxySelf(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	e2eProxyFill(t, &e)
	f := e2eGuest(e.x.fixture)
	f.token = e.token
	page := e.selfView(t, f)
	require.NotEmpty(t, page["proxyAt"])
	require.NotContains(t, page, "proxyReason")
	require.NotContains(t, page, "proxyDetail")
	require.Equal(t, "UNCONFIRMED", page["answerState"])
	confirmMyEntry(t, f, page)
	require.Equal(t, "CONFIRMED", e.selfView(t, f)["answerState"])
}
