// 在专库的独立事务交换办理顺序，确认企业锁后才读取对方刚占用的槽。
package data

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// entryMatter 构造同人跨公司发单或送核的锁内资料。
func entryMatter(id int64, kind string) per.Matter {
	return per.Matter{ID: id, Kind: kind, Stage: "PENDING", Subject: "person", Company: "company", Tenant: 1,
		Period: orgfacts.Period{From: "2026-12-23"}}
}

// readMatters 在锁内批量读取活跃的合成原单。
func readMatters(ctx context.Context, tx *ent.Tx) ([]per.Matter, error) {
	rows, err := tx.HcmPerExclusion.Query().Where(hcmperexclusion.TenantID(1), hcmperexclusion.ClosedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	// 本例只有同人同公司在办单。
	var result []per.Matter
	for _, row := range rows {
		result = append(result, entryMatter(row.CaseID, row.Kind))
	}
	return result, nil
}

// occupyMatter 在调用事务中完成重查和模拟发单登记。
func occupyMatter(ctx context.Context, c *ent.Client, q per.Matter) error {
	return staffTransaction(ctx, c, func(tx *ent.Tx) error {
		if _, _, err := perstore.RecheckMatters(ctx, tx, q, readMatters); err != nil {
			return err
		}
		// 不同业务键的互斥由矩阵决定，不能依赖数据库同键唯一。
		return tx.HcmPerExclusion.Create().SetTenantID(q.Tenant).SetCaseID(q.ID).SetRevisionID(q.ID).SetKind(q.Kind).
			SetSubjectKey(q.Subject).SetCompanyKey(q.Company).SetSlotKey(strconv.FormatInt(q.ID, 10)).Exec(ctx)
	})
}

// TestPER0033Concurrent 多类冲突只允许先持锁的一方提交。
func TestPER0033Concurrent(t *testing.T) {
	c, ctx := staffDatabase(t), t.Context()
	results := make(chan error, 3)
	for i, kind := range []string{"ENTRY", "ROSTER", "RESTORE"} {
		go func() { results <- occupyMatter(ctx, c, entryMatter(int64(i+1), kind)) }()
	}
	// 后两笔必须确认为业务冲突，数据库失败不能计作拦截。
	blocked := 0
	for range 3 {
		err := <-results
		if errors.Is(err, orgfacts.ErrConflict) {
			blocked++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if n, err := c.HcmPerExclusion.Query().Count(ctx); err != nil || n != 1 || blocked != 2 {
		t.Fatal("并发互斥失效", n, blocked, err)
	}
}

// TestPER0033LockReturns 锁内返回完整退组信号，可见结果不能暴露隐藏组号。
func TestPER0033LockReturns(t *testing.T) {
	c, ctx := staffDatabase(t), t.Context()
	q := entryMatter(1, "ENTRY")
	// 企业锁和读取均在同一事务。
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		shown, all, err := perstore.RecheckMatters(ctx, tx, q, loadLateGroups)
		if len(shown.ReturnGroups) != 1 || shown.ReturnGroups[0] != 3 || len(all) != 2 || all[0] != 2 || all[1] != 3 {
			t.Errorf("退组遗漏或泄露 %v %v", shown, all)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// loadLateGroups 一组不可见，重复命中仍退一次。
func loadLateGroups(context.Context, *ent.Tx) ([]per.Matter, error) {
	hidden, visible := entryMatter(2, "ROSTER"), entryMatter(3, "ROSTER")
	hidden.Company, visible.Company = "other", "other"
	hidden.LateMatch, visible.LateMatch, visible.Visible = true, true, true
	return []per.Matter{hidden, visible, hidden}, nil
}
