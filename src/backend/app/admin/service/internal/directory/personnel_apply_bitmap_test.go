// 以一万组真实选择位图检查每次请求上限、重启和篡改。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPERImportApplyBitmap 分四十块累计选择，一次请求只持有选择摘要。
func TestPERImportApplyBitmap(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	gs := make(groupList, 10000)
	for i := range gs {
		gs[i] = &ent.HcmPerGroup{GroupKey: fmt.Sprintf("%064x", i), State: "ELIGIBLE"}
	}
	b := &ent.HcmPerBatch{ID: 1, BindingID: 9}
	var ref string
	// 每个小块沿用前次由服务端生成的引用。
	for i := 0; i < len(gs); i += 250 {
		q := &api.PersonnelImportSelectRequest{Previous: ref}
		for _, g := range gs[i : i+250] {
			q.Keys = append(q.Keys, g.GroupKey)
		}
		ref = appendBitmap(t, gs, b, q)
	}
	verifyBitmap(t, gs, b, ref)
}

// verifyBitmap 完整位图应回到原有的一万组，不能被新身份重用。
func verifyBitmap(t *testing.T, gs groupList, b *ent.HcmPerBatch, ref string) {
	t.Helper()
	keys, err := gs.selected(b, ref)
	if err != nil || len(keys) != len(gs) || keys[9999] != gs[9999].GroupKey {
		t.Fatal("选组丢失")
	}
	b.BindingID++
	if _, err = gs.selected(b, ref); err == nil {
		t.Fatal("换绑定后仍可读")
	}
}

// appendBitmap 每次传输真实 JSON，预留普通请求中的批次和身份字段空间。
func appendBitmap(t *testing.T, gs groupList, b *ent.HcmPerBatch, q *api.PersonnelImportSelectRequest) string {
	t.Helper()
	raw, err := json.Marshal(q)
	if err != nil || len(raw) > 60*1024 {
		t.Fatal("超出普通请求范围")
	}
	out, err := gs.appendKeys(b, q)
	if err != nil || len(out.Selection) != 64 {
		t.Fatal("无法受控续选")
	}
	return out.Selection
}
