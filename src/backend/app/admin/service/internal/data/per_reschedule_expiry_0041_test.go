// 改期有效期重核证据只匹配同一修订、日期和当前照片版本，换图或换日即失效。
package data

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// expiryForm41 构造当前照片与有效期限比较依据的受控表单。
func expiryForm41(revision, asset, edition int64) []byte {
	raw, err := json.Marshal(map[string]any{
		"revision": revision,
		"originals": map[string]any{"document": "ID", "confirmed": true, "files": []map[string]any{
			{"id": asset, "edition": edition, "secret": 5, "uid": "uid-1", "category": "ID_BOTH", "scope": "case"}}},
		"comparisons": map[string]any{"ID_EXPIRY": map[string]any{"asset": asset, "generation": 1, "value": map[string]any{}, "scope": ""}},
	})
	if err != nil {
		panic(err)
	}
	return raw
}

// seedExpiry41 写入一张已批准原单和一条当前照片的有效期重核证据。
func seedExpiry41(t *testing.T, r *root41, day string) (*ent.HcmPerDocket, int64) {
	t.Helper()
	r.db.HcmPerDocket.UpdateOneID(r.dockA).SetForm(expiryForm41(r.revA, 10, 2)).SetOwnerEpoch(1).ExecX(r.ctx)
	d := r.db.HcmPerDocket.GetX(r.ctx, r.dockA)
	photo, err := CurrentPhoto(d, per.IDExpiry, day, "MANUAL")
	if err != nil {
		t.Fatal("当前照片依据不可用", err)
	}
	cmd := r.db.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("m1").SetActionCode("PER_RESCHEDULE_EXPIRY").
		SetObjectKey("case:11").SetRequestKey("expiry-1").SetRequestDigest(strings.Repeat("d", 64)).SetTraceID("trace").
		SetOutcome("COMPLETED").SetResultRef("3").SaveX(r.ctx)
	b := DateExpiryBasis{Revision: r.revA, Day: day, Conclusion: "CURRENT", PhotoBasis: photo.Basis, Asset: photo.Asset,
		Edition: photo.Edition, ViewProof: 1, Member: 3, Binding: 9, Epoch: 1, Actor: "m1", OwnerEpoch: 1}
	appendExpiry41(t, r, DateExpiryAppend{Doc: d, Command: cmd.ID, Basis: b, At: date41Old})
	return d, cmd.ID
}

// appendExpiry41 证据、命令与照片依据在同一事务中核对。
func appendExpiry41(t *testing.T, r *root41, q DateExpiryAppend) {
	t.Helper()
	tx, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = AppendDateExpiry(r.ctx, tx, q); err != nil {
		_ = tx.Rollback()
		t.Fatal("追加有效期证据失败", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}

}

// TestPER0041DateExpiryBinding 换图或换日不能沿用旧结论，过期结论缺原因不落库。
func TestPER0041DateExpiryBinding(t *testing.T) {
	r := seed41(t)
	day := date41New.Format(timeDateOnly41)
	d, _ := seedExpiry41(t, r, day)
	got := findExpiryTx41(t, r, d, day)
	if got == nil || got.Basis.Day != day {
		t.Fatalf("当前照片重核未匹配 %+v", got)
	}
	// 换照片版本后旧结论不再匹配。
	r.db.HcmPerDocket.UpdateOneID(r.dockA).SetForm(expiryForm41(r.revA, 11, 1)).ExecX(r.ctx)
	d = r.db.HcmPerDocket.GetX(r.ctx, r.dockA)
	if got = findExpiryTx41(t, r, d, day); got != nil {
		t.Fatal("换照片后旧重核仍有效", got)
	}
	// 换新日期同样不能沿用。
	r.db.HcmPerDocket.UpdateOneID(r.dockA).SetForm(expiryForm41(r.revA, 10, 2)).SetOwnerEpoch(1).ExecX(r.ctx)
	d = r.db.HcmPerDocket.GetX(r.ctx, r.dockA)
	if got = findExpiryTx41(t, r, d, date41Old.Format(timeDateOnly41)); got != nil {
		t.Fatal("换日期后旧重核仍有效", got)
	}
	checkExpiredReason41(t, r, d, day)
}

// checkExpiredReason41 已过期仍通过却缺密封说明会被拒绝。
func checkExpiredReason41(t *testing.T, r *root41, d *ent.HcmPerDocket, day string) {
	t.Helper()
	_, err := AppendDateExpiry(r.ctx, mustTx41(t, r), DateExpiryAppend{Doc: d, Command: 1, At: date41Old, Basis: DateExpiryBasis{Revision: r.revA, Day: day,
		Conclusion: "EXPIRED", PhotoBasis: "basis", Asset: 10, Edition: 2, ViewProof: 1, Member: 3, Binding: 9, Epoch: 1, Actor: "m1", OwnerEpoch: 1}})
	if !errors.Is(err, flow.ErrInvalid) {
		t.Fatal("过期且无原因未被拒绝", err)
	}
}

const timeDateOnly41 = "2006-01-02"

// findExpiryTx41 每次用独立事务查询，失败回滚。
func findExpiryTx41(t *testing.T, r *root41, d *ent.HcmPerDocket, day string) *DateExpiryRecord {
	t.Helper()
	tx, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	got, err := FindDateExpiry(r.ctx, tx, DateExpiryLookup{Doc: d, Revision: r.revA, Day: day})
	if err != nil {
		t.Fatal("查询重核结论失败", err)
	}
	return got
}

// mustTx41 建立独立事务供一次性写入断言使用，测试结束回滚。
func mustTx41(t *testing.T, r *root41) *ent.Tx {
	t.Helper()
	// 让清理函数在测试上下文取消后仍能回滚。
	tx, err := r.db.Tx(context.WithoutCancel(r.ctx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// 过期拒绝路径必须完整回滚。
		if err := tx.Rollback(); err != nil {
			t.Error(err)
		}
	})
	return tx
}
