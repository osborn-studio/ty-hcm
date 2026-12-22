// 真实 PostgreSQL 锁下检查同源重试与序列回滚，只调用内部生效事务。
package server_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// confirmation 保存此次独立核准行和已通过审批的原单。
type confirmation struct {
	*matchEnv                 // 本机隔离库
	q         perstore.Lookup // 核准行
	revision  int64           // 原单修订
	policy    int64           // 当前编号规则
}

// newConfirmation 企业规则预建序列，初始从 7 开始。
func newConfirmation(t *testing.T) *confirmation {
	t.Helper()
	m := newMatchEnv(t)
	m.matchRule(t)
	m.approve(t, "row-a", sourceRow())
	r := m.approvalRevision(t, m.book.ID, "row-a")
	policy := m.policy(t, "NUMBER", "people", object{"series": "permanent", "prefix": "P", "width": 4, "company": "co1"})
	ctx := viewer.NewSystemViewerContext(t.Context())
	m.db.Client.HcmPerCounter.Create().SetTenantID(m.book.TenantID).SetSeriesKey("permanent").
		SetNextValue(7).SetPolicyID(policy.ID).SaveX(ctx)
	q := perstore.Lookup{Tenant: m.book.TenantID, Book: m.book.ID, Store: "S1", Key: "row-a", Version: 1, Day: time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)}
	return &confirmation{m, q, r.ID, policy.ID}
}

// confirmResult 确认时只回读已提交的档案。
type confirmResult struct {
	person *ent.HcmPerPerson // 人员
	err    error             // 事务错误
}

// issue 由调用方管理事务，失败时不留下人员或号码。
func (c *confirmation) issue(ctx context.Context, gate *sync.WaitGroup) confirmResult {
	tx, err := c.db.Client.Tx(ctx)
	// 确保两个连接都已尝试建立事务。
	if gate != nil {
		gate.Done()
		gate.Wait()
	}
	if err != nil {
		return confirmResult{nil, err}
	}
	defer cleanup.Finish(tx.Rollback)

	p, err := c.q.ConfirmNew(ctx, tx, c.revision)
	if err != nil {
		return confirmResult{nil, err}
	}
	// 回执由外层提交结果决定。
	return confirmResult{p, tx.Commit()}
}

// verifyCount 同时核对永久号计数、档案、外部归属和核验归属。
func (c *confirmation) verifyCount(t *testing.T, n int) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	seq := db.HcmPerCounter.Query().OnlyX(ctx)
	if seq.NextValue != int64(7+n) || seq.Version != int64(1+n) || db.HcmPerPerson.Query().CountX(ctx) != n ||
		db.HcmPerIdentifier.Query().CountX(ctx) != 2*n {
		t.Fatal("计数器或档案归属数量不符")
	}
}

// TestPERMatchConfirmRace 两个独立连接并发确认一个已核准来源。
func TestPERMatchConfirmRace(t *testing.T) {
	c := newConfirmation(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	gate := new(sync.WaitGroup)
	gate.Add(2)
	results := make(chan confirmResult, 2)
	for range 2 {
		go func() { results <- c.issue(ctx, gate) }()
	}

	// 收齐两个独立事务结果再核验。
	a, b := <-results, <-results
	ensure(t, a.err)
	ensure(t, b.err)
	if a.person.ID != b.person.ID || a.person.PersonNo != "P0007" || b.person.PersonNo != "P0007" {
		t.Fatal("同源重复取号")
	}
	c.verifyCount(t, 1)
}

// TestPERMatchConfirmRollback 已取号仍可由生效事务回滚，重试保留原序列值。
func TestPERMatchConfirmRollback(t *testing.T) {
	c := newConfirmation(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := c.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	_, err = c.q.ConfirmNew(ctx, tx, c.revision)
	ensure(t, err)
	ensure(t, tx.Rollback())
	c.verifyCount(t, 0)
	// 重试须沿用回滚前的序列起点。
	result := c.issue(ctx, nil)
	ensure(t, result.err)
	if result.person.PersonNo != "P0007" {
		t.Fatal("失败事务消耗了号码")
	}
	c.verifyCount(t, 1)
}

// TestPERMatchConfirmGuard 旧版本、错误原单、过期编号策略都不能触碰计数器。
func TestPERMatchConfirmGuard(t *testing.T) {
	c := newConfirmation(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	wrong := *c
	wrong.q.Version++
	rejectConfirmation(t, &wrong)
	wrong = *c
	wrong.revision = c.approvalRevision(t, c.book.ID, "other").ID
	rejectConfirmation(t, &wrong)
	// 截止日已失效，不能在边界当天取号。
	c.db.Client.HcmPerPolicy.UpdateOneID(c.policy).SetValidUntil(c.q.Day).ExecX(ctx)
	rejectConfirmation(t, c)
}

// rejectConfirmation 拒绝必须不返回人且不写入任何号码。
func rejectConfirmation(t *testing.T, c *confirmation) {
	t.Helper()
	got := c.issue(viewer.NewSystemViewerContext(t.Context()), nil)
	if got.err == nil || got.person != nil {
		t.Fatal("不合格的来源被确认")
	}
	c.verifyCount(t, 0)
}

// TestPERMatchConfirmWrongPerson 其他人已占用核验标识时不能另建档案或领用其号码。
func TestPERMatchConfirmWrongPerson(t *testing.T) {
	c := newConfirmation(t)
	c.matchPerson(t, c.book.ID, "P0099", "c")
	ctx := viewer.NewSystemViewerContext(t.Context())
	got := c.issue(ctx, nil)
	if got.err == nil || got.person != nil {
		t.Fatal("从其他人员的核验标识取得永久号")
	}
	if c.db.Client.HcmPerPerson.Query().CountX(ctx) != 1 || c.db.Client.HcmPerCounter.Query().OnlyX(ctx).NextValue != 7 {
		t.Fatal("错误身份绑定仍占用了号码")
	}
}

// TestPERMatchConfirmReplacement 已审批的来源编号和版本不得对应后来替换的人员。
func TestPERMatchConfirmReplacement(t *testing.T) {
	c := newConfirmation(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := sourceRow()
	row["external"] = "0008"
	raw, digest := digestSpec(t, row)
	ensure(t, os.WriteFile(filepath.Join(c.dir, digest+".json"), raw, 0600))
	// 即使有人同时替换同版本的规则摘要，独立审批原件也不能授权新内容。
	policy := c.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.Kind("APPROVAL")).OnlyX(ctx)
	var spec object
	ensure(t, json.Unmarshal(policy.Spec, &spec))
	spec["fileDigest"] = digest
	raw, sum := digestSpec(t, spec)
	policy.Update().SetSpec(raw).SetDigest(sum).ExecX(ctx)
	rejectConfirmation(t, c)
}
