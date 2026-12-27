// P10 只写备注不能改变任职或姓名，重登时仍按本次原文许可投影。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0062NotePreserves 修改、重登、回查同一个员工，独立验证原值与字段缺席。
func TestPER0062NotePreserves(t *testing.T) {
	a, spec := liveRoster(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPerson.Query().OnlyX(ctx)
	in := noteInput(t, a, spec["arrivalDate"])
	a.reader.call(t, rosterPath+"note", in, 200)
	restartPersonnel(t, a.reader)
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": spec["arrivalDate"]}))
	// 直接核原档和页面，不能只看备注回执。
	next := db.HcmPerPerson.Query().OnlyX(ctx)
	if old.DisplayName != next.DisplayName || old.PersonNo != next.PersonNo || old.PersonKey != next.PersonKey || old.ID != next.ID || old.State != next.State || old.ProofRef != next.ProofRef {
		t.Fatal("改动了其他原值")
	}
	if _, ok := row["name"]; ok || row["note"] != "交接确认" || row["staffNo"] != "0007" || row["version"] != "2" {
		t.Fatal("重登后的备注或原值有误")
	}
}
