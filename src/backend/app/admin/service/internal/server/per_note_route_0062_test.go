// P10、P83 从实际名册入口写入工作备注，另一公司与原人员记录不得出现该值。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// material62 备注密封、用途计期和分块互斥只从正式 HTTP 提供器装配。
func material62(t *testing.T, a *approvalEnv) {
	t.Helper()
	var k envelope.EnvelopeKeys
	k.Tenant, k.Version = 1, 1
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	path := vaultFile19(t, []keyRow19{{Item: "NOTE", EnvelopeKeys: k}})
	t.Setenv("PLAT_PER_KEYS_FILE", path)
	keys, err := data.LoadPersonnelKeys(path)
	ensure(t, err)
	// 各会话共享同一平台指针，正式提供器一次性补齐全部材料依赖。
	a.reader.http = server.NewPersonnelHTTP(a.platform, a.db.Client, keys)
	a.checker.http = a.reader.http
}

// TestPER0062Route 先写实际主岗，再开第二份工作，原备注仅归首份工作。
func TestPER0062Route(t *testing.T) {
	a, spec := liveRoster(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	first := db.HcmPerEmployment.Query().OnlyIDX(ctx)
	before := db.HcmPerPerson.Query().OnlyX(ctx)
	day := time.Now().UTC().Format(time.DateOnly)
	in := noteInput(t, a, day)
	a.reader.call(t, rosterPath+"note", in, 200)
	person := db.HcmPerPerson.Query().OnlyX(ctx)
	if person.Note != nil || person.Version != before.Version || db.HcmPerNote.Query().CountX(ctx) != 1 {
		t.Fatal("工作备注写到了人员或未形成独立版本")
	}
	// 备注和密文必须指回刚才的实际工作及其唯一受理命令。
	note := db.HcmPerNote.Query().OnlyX(ctx)
	if note.EmploymentID != first || note.Edition != 1 || note.SecretID == nil || valueNote62(db.HcmPerSecret.GetX(ctx, *note.SecretID).CommandID) != note.CommandID {
		t.Fatal("工作备注没有归属原命令")
	}
	otherNote62(t, a, spec, day)
}

// otherNote62 在同人双雇佣的名册中按公司查看每一份工作。
func otherNote62(t *testing.T, a *approvalEnv, spec object, day string) {
	t.Helper()
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	out := freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	// 使用全新查询检查读口，避免只检查保存返回值。
	for company, want := range map[string]string{"co1": "交接确认", "co2": ""} {
		r := oneRoster(t, rosterQuery(t, a.reader, object{"day": day, "company": company}))
		if text, _ := r["note"].(string); text != want {
			t.Fatal("备注串到其他工作", company)
		}
	}
}

// valueNote62 未关联命令的密文不能通过工作归属断言。
func valueNote62(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// TestPER0062PastRoute 同一主岗在昨天和今天都有效，历史入口仍不可写也不出现后加的正文。
func TestPER0062PastRoute(t *testing.T) {
	a := rosterFixture(t)
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	now := time.Now().In(loc)
	last := now.AddDate(0, 0, -1)
	priorRosterSample(t, a, last)
	past := last.Format(time.DateOnly)
	a.reader.call(t, rosterPath+"note", noteInput(t, a, past), 403)
	// 当日编辑通过后，回到昨天可见同一份工作，不能看到今天的版本。
	a.reader.call(t, rosterPath+"note", noteInput(t, a, now.Format(time.DateOnly)), 200)
	old := oneRoster(t, rosterQuery(t, a.reader, object{"day": past}))
	if old["note"] != "" || old["version"] != "0" || a.db.Client.HcmPerNote.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("历史入口泄露新版或产生写入")
	}
}
