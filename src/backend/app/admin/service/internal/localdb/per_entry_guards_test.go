// 合拆依赖在本次办理事务内核对，缺席或有异议均不得恢复办理。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// guards29 只为合成原单提供已核实的在办、交接和证明结果。
type guards29 struct {
	tx     *ent.Tx // 需要核对的实际事务
	denied string  // 本次拒绝的检查
}

// check 确认依赖取得原事务、原修订和两人的全量工作。
func (g guards29) check(tx *ent.Tx, s directory.ResolutionScope, kind string) error {
	if g.tx != nil && g.tx != tx || s.Case <= 0 || s.Revision <= 0 || len(s.Facts.Jobs) < 2 || g.denied == kind {
		return roles.ErrForbidden
	}
	return nil
}

// RequireClear 只模拟在办单据检查。
func (g guards29) RequireClear(_ context.Context, tx *ent.Tx, s directory.ResolutionScope) error {
	return g.check(tx, s, "conflict")
}

// RequireContinuity 只模拟管理交接的连续性复查。
func (g guards29) RequireContinuity(_ context.Context, tx *ent.Tx, s directory.ResolutionScope) error {
	return g.check(tx, s, "handover")
}

// materials 只确认用例事先准备好的证明和双方授权。
func (g guards29) materials(_ context.Context, tx *ent.Tx, s directory.ResolutionScope, k directory.ResolutionReview) error {
	if k.History[0].RevisionID != s.Revision {
		return roles.ErrForbidden
	}
	return g.check(tx, s, "materials")
}

// TestPER0029Dependencies 逐个撤销依赖和核实结果，防止默认放行。
func TestPER0029Dependencies(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	for _, kind := range []string{"no-guards", "no-materials", "conflict", "handover", "materials", "no-compare"} {
		var want error
		err := f.write(func(tx *ent.Tx) error {
			g := guards29{tx: tx, denied: kind}
			v := q
			v.Guards, v.Materials = g, g.materials
			want = removeGuard29(&v, kind)
			_, err := v.Evaluate(f.ctx, tx)
			return err
		})
		require.ErrorIs(t, err, want, kind)
	}
}

// removeGuard29 依赖缺席和依赖明确拒绝分别对应不可用与无权。
func removeGuard29(v *directory.ResolutionApplication, kind string) error {
	want := roles.ErrForbidden
	switch kind {
	case "no-guards":
		v.Guards = nil
		want = data.ErrPERDependency
	case "no-materials":
		v.Materials = nil
		want = data.ErrPERDependency
	case "no-compare":
		v.Raw = []byte("synthetic")
		want = data.ErrPERDependency
	}
	return want
}
