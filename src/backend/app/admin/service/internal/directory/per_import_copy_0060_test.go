// 按已受理的登记或名单组复制物理行，禁止换人、串公司或改写原件。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// copyLedger60 只按原件中实际受理的组读取主账及全部子命令。
func copyLedger60(t *testing.T, ctx context.Context, db *ent.Client, k perstore.ImportRef) perstore.ImportLedger {
	t.Helper()
	l, err := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{k})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestPER0060CopyGroup 真实跨账套镜像回执逆序，副本仍按原件行号升序且不带同名者。
func TestPER0060CopyGroup(t *testing.T) {
	ctx, db := dirEntFixture(t)
	q := ready60(t, ctx, db)
	f := newImportFixture(t)
	rows, err := f.first.Layout.Check(f.raw)
	if err != nil {
		t.Fatal(err)
	}
	l := copyLedger60(t, ctx, db, q.Attempt.Ref)
	// 明确区分指定人的全部原行和无权读取另一人的原件。
	check := func(subject string, want []int) {
		t.Helper()
		got, e := l.AdoptionRows(q.Attempt, q.Receipt, rows, subject)
		if (e == nil) != (want != nil) || !slices.Equal(got, want) {
			t.Fatal("名单副本范围", got, e)
		}
	}
	check("甲", []int{2, 3})
	check("乙", nil)
	// 只修改同一组中的第二家公司待遇，整组不得提交。
	rows[1].Values["工资金额"] = "100.00"
	check("甲", nil)
}

// TestPER0059CopyHire 只在原登记、原物理行、同一真实草稿和受理命令一致时归单。
func TestPER0059CopyHire(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	r := originalDraft(c)
	l := copyLedger60(t, ctx, db, c.Attempt.Ref)
	rows := []perfile.Row{{Tab: string(perfile.HireLayout), Line: 2, Values: map[string]string{"入职登记号": "0007", "公司": "公司"}}}
	got, err := l.AdoptionRows(c.Attempt, r, rows, "本人")
	if err != nil || !slices.Equal(got, []int{2}) {
		t.Fatal("原登记", err)
	}
	// 受理凭据只适用于原单原修订。
	r.Revision++
	if got, e := l.AdoptionRows(c.Attempt, r, rows, "本人"); e == nil || len(got) > 0 {
		t.Fatal("错修订")
	}
	r.Revision--
	rows[0].Line++
	if got, e := l.AdoptionRows(c.Attempt, r, rows, "本人"); e == nil || len(got) > 0 {
		t.Fatal("换行")
	}
}
