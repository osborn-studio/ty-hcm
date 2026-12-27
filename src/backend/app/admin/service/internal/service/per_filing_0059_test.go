// 即便发单服务已给出待填写回执，缺少同事务归单也不得交付。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0059Filing 发单前件、当前用途和正式内容副本缺一不可。
func TestPER0059Filing(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	v := p.lines[0]
	k := HireKey{Basis: p.plan.Basis, Group: p.plan.Groups[0].Unit, Person: v.person, Match: v.match}
	if k.Group.Key != v.notice.Key {
		k.Group = p.plan.Groups[1].Unit
	}
	i := &fakeHireTx{key: k, db: &fakeHires{}}
	called := false
	a := &filedIssuer{HireIssuer: i, use: func(_ context.Context, _ *ent.Tx, r perstore.ImportReceipt) (data.Adoption, error) {
		called = true
		if r.State != "ACCEPTED" || r.Case < 1 {
			t.Fatal("未核真实受理")
		}
		return data.Adoption{}, nil
	}}
	// 明确缺少正式用途和原件，未挂接的回执不能成功返回。
	if out, err := k.apply(t.Context(), a, v.row); err == nil || out.Case != 0 || !called {
		t.Fatal("未归单仍返回成功", err)
	}
	called = false
	i.db.bad = true
	if _, err := k.apply(t.Context(), a, v.row); err == nil || called {
		t.Fatal("错误用途进入归单")
	}
}
