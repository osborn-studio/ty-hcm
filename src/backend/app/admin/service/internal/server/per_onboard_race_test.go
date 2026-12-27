// 两份真实受理和独立审批指令并发争额，跨雇主复用须有明确的原人核验。
package server_test

import (
	"crypto/rand"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	// 仅回读隔离库的原指令、原修订及业务事实。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/pkg/entgo/viewer"
)

// secondOrigin 第二雇主提供相同的原人核验号和明确的永久号，竞争人使用完全不同的核验身份。
func secondOrigin(t *testing.T, a *approvalEnv, company string) {
	t.Helper()
	row := sourceRow()
	row["external"] = "0008"
	if company == "co1" {
		row["verified"], row["name"] = strings.Repeat("d", 64), "第二合成员工"
	} else {
		row["personNo"] = "P0007"
		seedMatrix12(t, a, company)
	}
	raw, sum := digestSpec(t, row)
	ensure(t, os.WriteFile(filepath.Join(a.dir, sum+".json"), raw, 0600))
	// 匹配规则及来源公司必须均由核准件确定。
	a.policy(t, "MATCH", "check-b", object{"domain": "ext", "company": company, "verifiedType": "test"})
	a.policy(t, "APPROVAL", "row-b", object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(a.book.ID), "store": a.store,
		"company": company, "fileDigest": sum, "domain": "ext", "matchRule": "check-b", "numberRule": "people"})
}

// freeEntry 免预占只改变送审时点，正式占用必须使用原单批准的唯一单位。
func freeEntry(t *testing.T, a *approvalEnv, spec object, unit string) object {
	t.Helper()
	key, company := spec["sourceKey"], spec["company"]
	// 业务日以账套时区为准，避免与离职日期跨日错位。
	day := accessFixtureDay(t, time.Now(), a.book.TimeZone)
	q := draftCreate()
	q["sourceKey"], q["updateMask"] = key, "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	staff := "0007"
	if key == "row-b" {
		staff = "0008"
	}
	q["data"] = object{"staffNo": staff, "arrivalDate": day, "employerKey": company, "relation": "full", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "seat-" + key.(string)}
	saved := a.reader.call(t, draftPath+"create", q, 200)
	// 原件上传、名额与到岗均使用同一预留段号。
	a.policy(t, "APPROVAL", "seat-"+key.(string), object{"bookId": spec["bookId"], "company": company, "store": a.store, "sourceKey": key, "sourceVersion": "1",
		"segmentNo": saved["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": unit, "share": "share1", "amount": "1", "reserve": false})
	upload := draftFile(saved, draftImage(t))
	upload["target"].(object)["sourceKey"] = key
	spec["segmentNo"], spec["arrivalDate"], spec["revisionId"] = saved["segmentNo"], day, saved["revisionId"]
	return a.reader.call(t, draftPath+"upload", upload, 200)
}

// freeReady 规则按雇主独立发布，每份入职都经过独立终审。
func freeReady(t *testing.T, a *approvalEnv, spec object, unit string) object {
	t.Helper()
	saved := freeEntry(t, a, spec, unit)
	if spec["sourceKey"] == "row-a" || spec["company"] != "co1" {
		q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
		q["source"].(object)["sourceKey"] = spec["sourceKey"]
		a.call(t, approvalPath+"publish", q, 200)
	}
	out := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	out = approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	a.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	return out
}

// TestPEROnboardLastUnit 双连接独立命令，末席最多一份真实生效。
func TestPEROnboardLastUnit(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	secondOrigin(t, a, "co1")
	b := maps.Clone(spec)
	b["sourceKey"] = "row-b"
	left, right := freeReady(t, a, spec, "unit1"), freeReady(t, a, b, "unit1")
	calls := []object{pendingAction(t, a.reader, entryAction(left, "DISPATCH")), pendingAction(t, a.reader, entryAction(right, "DISPATCH"))}
	codes := a.raceEntries(calls)
	// 失败的一单不能产生半份人、任职、编号消耗或成功回执。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if codes[0] != 200 || codes[1] != 200 && codes[1] != 409 || db.HcmPerClaim.Query().Where(hcmperclaim.State("APPLIED")).CountX(ctx) != 1 {
		t.Fatal("并发争额未正确收敛", codes)
	}
	verifyOnboard(t, a)
	if db.HcmPerCounter.Query().OnlyX(ctx).NextValue != 8 {
		t.Fatal("失败方消耗了序号")
	}
}

// TestPEROnboardEmployers 同一人入职两家真实雇主，有独立凭据及名额。
func TestPEROnboardEmployers(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	secondOrigin(t, a, "co2")
	b := maps.Clone(spec)
	// 同一门店的另一份雇佣必须独立核准。
	b["company"], b["sourceKey"], b["payor"], b["legal"] = "co2", "row-b", "co2", "co2"
	other := freeReady(t, a, b, "unit2")
	result := approvalConfirm(t, a.reader, entryAction(other, "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if result["execution"] != "APPLIED" || db.HcmPerPerson.Query().OnlyX(ctx).PersonNo != "P0007" || db.HcmPerCounter.Query().OnlyX(ctx).NextValue != 8 {
		t.Fatal("异雇主不能复用核准原人", result["execution"])
	}
	if db.HcmPerEmployment.Query().CountX(ctx) != 2 || db.HcmPerSegment.Query().CountX(ctx) != 2 || db.HcmPerSeat.Query().CountX(ctx) != 2 || db.HcmPerEffect.Query().CountX(ctx) != 2 {
		t.Fatal("缺少第二份雇佣事实")
	}
}
