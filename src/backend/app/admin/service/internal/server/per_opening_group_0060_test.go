// 两家公司同一人由同一次双人核对建档，各自保留原号、实际入职日及工资。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
)

// pairOpening60 使用正式模板和两家公司独立的启用、岗位和工资政策。
func pairOpening60(t *testing.T, x *formal0037) string {
	t.Helper()
	x.secondCompany0037(t)
	x.secondPolicy0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co2", "enabledFrom": x.day})
	raw, err := base64.StdEncoding.DecodeString(openingFile60(t, x))
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	second := append([]string(nil), sheets[0].Rows[1]...)
	second[4], second[5], second[8], second[11], second[14] = "0009", "co2", "post2", "4275.00", "2022-06-15"
	sheets[0].Rows = append(sheets[0].Rows, second)
	raw, err = perfile.Workbook(sheets)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// TestPER0060FormalGroup 核对之前两边都没有工作，重放时两边都不重建。
func TestPER0060FormalGroup(t *testing.T) {
	x := startFormal0037(t)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	perDirect(t, x.fixture, x.maker.User.UserID, "enroll_submit")
	perDirect(t, x.fixture, x.checkerHR.User.UserID, "enroll_check")
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": pairOpening60(t, x)}
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	require.Zero(t, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	// 同一人不能按公司拆开确认。
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	assertGroup60(t, x)
}

// assertGroup60 对实际生成的雇佣、主岗和工资核实归属。
func assertGroup60(t *testing.T, x *formal0037) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	expected := map[string]string{"co1": "2020-01-02", "co2": "2022-06-15"}
	for _, j := range db.HcmPerEmployment.Query().AllX(ctx) {
		require.Equal(t, p.ID, j.PersonID)
		require.Equal(t, expected[j.EmployerKey], j.HiredOn.Format("2006-01-02"))
		delete(expected, j.EmployerKey)
	}
	require.Empty(t, expected)
	require.Equal(t, 2, db.HcmPerSegment.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerPay.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerStaffOwner.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerImportLine.Query().CountX(ctx))
}
