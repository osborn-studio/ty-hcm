// 两份独立批准的真实指令在相同的原人员上竞争。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
)

// competingEntry 新雇主的批准行指向被合并一方，不能将同一人另建。
func (a *termEnv) competingEntry(t *testing.T) object {
	t.Helper()
	row := sourceRow()
	row["external"], row["personNo"] = "0009", "P0007"
	raw, sum := digestSpec(t, row)
	ensure(t, os.WriteFile(filepath.Join(a.dir, sum+".json"), raw, 0600))
	a.policy(t, "MATCH", "check-c", object{"domain": "ext", "company": "co2", "verifiedType": "test"})
	a.policy(t, "APPROVAL", "row-c", object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(a.book.ID), "store": a.store,
		"company": "co2", "fileDigest": sum, "domain": "ext", "matchRule": "check-c", "numberRule": "people"})
	// 原雇主的入职批准仍须独立保留。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	first := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).FirstX(ctx)
	ensure(t, json.Unmarshal(first.Spec, &spec))
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-c", "co2", "co2"
	return freeReady(t, a.approvalEnv, spec, "unit3")
}

// TestPERResolutionEntryRace 新增关系先落地使原清单过期，合并先落地则旧人号失效。
func TestPERResolutionEntryRace(t *testing.T) {
	a, pair := mergePair(t)
	other := a.competingEntry(t)
	merge := a.resolveApproval(t, a.resolutionSource(t, "MERGE", pair))
	calls := []object{pendingAction(t, a.reader, entryAction(merge, "DISPATCH")), pendingAction(t, a.reader, entryAction(other, "DISPATCH"))}
	codes := a.raceEntries(calls)
	if codes[0] != 200 || codes[1] != 200 && codes[1] != 409 {
		t.Fatal("并发响应", codes)
	}
	// 在数据库上独立核验唯一效果，既不能同时生效也不能全部丢失。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	jobs := db.HcmPerEmployment.Query().CountX(ctx)
	changed := db.HcmPerResolution.Query().CountX(ctx) > 0
	if (p.State == "MERGED") != changed || changed && jobs != 2 || !changed && jobs != 3 || db.HcmPerPerson.Query().CountX(ctx) != 2 {
		t.Fatal("竞争未唯一收敛", jobs, p.State)
	}
}
