// 当前原单中获权的资料清除后，页面保留日期。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// TestPERPage0003PurgedHTTP 从原单确认清除后的本人和经办视图。
func TestPERPage0003PurgedHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	db, ctx := e.x.db.Client, e.x.ctx
	row := db.HcmPerDocket.Query().Where(dk.CaseID(cardID27(t, e.caseID))).OnlyX(ctx)
	var form data.FormContent
	require.NoError(t, json.Unmarshal(row.Form, &form))
	when := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	db.HcmPerSecret.UpdateOneID(form.Fields["phone"].Ref).SetPurgedAt(when).ClearCipher().SetEraseState("PURGED").ExecX(ctx)
	// 同一份清除回执在两个独立入口均可见，原值在两处都消失。
	mine := f.call(t, selfRead0037Path, object{"caseId": e.caseID}, 200)
	hr := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "VERIFY"}, 200)
	for _, page := range []object{mine, hr} {
		require.NotContains(t, page["values"], "phone")
		require.Equal(t, "已清除 2026-11-02", page["cleared"].(object)["phone"])
	}
}
