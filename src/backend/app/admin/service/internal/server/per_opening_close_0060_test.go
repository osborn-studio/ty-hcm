// 启用完成后管理员收回两类临时授权，能力投影和旧请求立即失效。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0060OpeningClose 从正式双人核对到管理员收权，验证旧回执也不能绕过当前权限。
func TestPER0060OpeningClose(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": openingFile60(t, x)}
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	check := openingCheck60(x.reader.call(t, openingPath60+"submit", q, 200))
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	// 关闭前后分别核对两个操作者能看到的按钮。
	assertOpeningActions60(t, x, true)
	revokeOpeningActions60(t, x)
	assertOpeningActions60(t, x, false)
	x.reader.call(t, openingPath60+"preview", q, 403)
	x.reader.call(t, openingPath60+"submit", q, 403)
	x.checker.call(t, openingPath60+"review", check, 403)
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}

// assertOpeningActions60 确认两人都按当时的实际授权展示按钮。
func assertOpeningActions60(t *testing.T, x *formal0037, visible bool) {
	t.Helper()
	maker := fmt.Sprint(x.reader.call(t, perCapabilitiesPath, nil, 200)["items"])
	checker := fmt.Sprint(x.checker.call(t, perCapabilitiesPath, nil, 200)["items"])
	for action, items := range map[string]string{"enroll_submit": maker, "enroll_check": checker} {
		if visible {
			require.Contains(t, items, action)
		} else {
			require.NotContains(t, items, action)
		}
	}
}

// revokeOpeningActions60 管理员使用授权版本通过正式撤销入口逐笔收回临时直授。
func revokeOpeningActions60(t *testing.T, x *formal0037) {
	t.Helper()
	b := &crossBook60{x: x}
	revoke := func(user uint32, action string) {
		g := b.grantIn(t, x.book.ID, user, action)
		in := directRequest(t, x.fixture, g.UserID, "REVOKE")
		in["recordId"], in["recordVersion"] = g.ID, g.Version
		directCommit(t, x.fixture, in)
	}
	revoke(x.maker.User.UserID, "enroll_submit")
	revoke(x.maker.User.UserID, "enroll_check")
	revoke(x.checkerHR.User.UserID, "enroll_check")
}
