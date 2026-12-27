// P10、P18 跨日断线后仅回原工作、原命令版本，最新原文仍须从当前名册查。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0062DelayedNote 备注有后继版本时，重送第一版未收回执的请求不能给出第二版正文。
func TestPER0062DelayedNote(t *testing.T) {
	a := rosterFixture(t)
	priorRosterSample(t, a, time.Now().UTC().AddDate(0, 0, -1))
	day, next := noteDays12(t, a)
	first := noteInput(t, a, day)
	saved := a.reader.call(t, rosterPath+"note", first, 200)
	second := noteInput(t, a, day)
	second["note"] = "新的工作备注"
	a.reader.call(t, rosterPath+"note", second, 200)
	// 旧页失效后只回应已受理的版本，不得新写或复原原文。
	changeNoteDay12(t, a, next)
	out := a.reader.call(t, rosterPath+"note", first, 200)
	if saved["version"] != "1" || out["version"] != saved["version"] || out["note"] != "" || out["name"] != nil {
		t.Fatal("回执串版或泄露旧正文")
	}
	if a.db.Client.HcmPerNote.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 2 {
		t.Fatal("重复追加工作备注")
	}
}
