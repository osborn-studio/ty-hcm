package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071ProxyDenied 无入职办理权的人直调代录不得改变原单。
func TestPER0071ProxyDenied(t *testing.T) {
	x := startFormal0037(t)
	doc := x.register0037(t)
	before := x.db.Client.HcmPerDocket.GetX(x.ctx, doc.ID)
	q := object{"target": verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID), "requestId": rand.Text(),
		"updateMask": []string{"name"}, "values": object{"name": "越权代录姓名"}}
	x.checker.call(t, verifyPath+"proxy/save", q, 403)
	after := x.db.Client.HcmPerDocket.GetX(x.ctx, doc.ID)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Form, after.Form)
}
