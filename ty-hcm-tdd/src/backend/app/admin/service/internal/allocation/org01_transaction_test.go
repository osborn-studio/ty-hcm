// 事务内 SQL 仅计类别和次数，不收集语句及参数。
package allocation

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"log"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestORG01TransactionSQL 同一人与同一目录在单角色和双角色下批量读取。
func TestORG01TransactionSQL(t *testing.T) {
	f := prepareEditor(t)
	f.extendReviewLimit()
	one := f.editorReads(1)
	two := f.editorReads(2)
	// 双角色与单角色多行分别对照。
	multi := f.editorReads(1, "east", "west")
	t.Logf("同角色双行 %+v", multi)
	if multi != one {
		t.Fatal("多行查询非批量")
	}
	t.Logf("单角色 %v，双角色 %v", one, two)
	if one.reads == 0 || one.book == 0 || one.role == 0 || one != two {
		t.Fatal("读取次数或账套查询随角色增长")
	}
}

// editorSQL 读按总数、账套和角色区分，写按语句另计。
type editorSQL struct {
	reads  int // 总查询次数。
	book   int // 读取账套日历。
	role   int // 角色读取。
	writes int // 写入语句。
}

// Write 只记类别，避免输出 SQL 和实参。
func (q *editorSQL) Write(p []byte) (int, error) {
	line := string(p)
	// 批量返回主键的 INSERT 也归入写入。
	switch {
	case strings.Contains(line, "query=SELECT"):
		q.reads++
		if strings.Contains(line, "FROM "+`"`+hcmbook.Table+`"`) {
			q.book++
		}
		// 核实角色按批次加载。
		if strings.Contains(line, "FROM "+`"`+role.Table+`"`) {
			q.role++
		}
	case strings.Contains(line, "query=INSERT"), strings.Contains(line, "query=UPDATE"), strings.Contains(line, "query=DELETE"):
		q.writes++
	}
	return len(p), nil
}

// editorReads 每个样本在独立预演事务中准备同一人员，排除准备与回滚的查询。
func (f *editorFixture) editorReads(n int, stores ...string) editorSQL {
	f.t.Helper()
	q := &editorSQL{}
	defer f.traceQueries(q)()
	tx := f.target()
	*q = editorSQL{}
	// 实际采样只包括一次 ApplyEditor。
	rows := f.inputs()[:n]
	if len(stores) > 0 {
		rows[0].Choices[0].ObjectIds = stores
	}
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, rows); err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		f.t.Fatal(err)
	}
	return *q
}

// traceQueries 仅切换当前串行测试的记录器，返回还原操作。
func (f *editorFixture) traceQueries(q *editorSQL) func() {
	original := f.db
	previous := log.Writer()
	log.SetOutput(q)
	f.db = original.Debug()
	return func() { f.db = original; log.SetOutput(previous) }
}

// extendReviewLimit 同一角色可授两家，保持核准目录不变。
func (f *editorFixture) extendReviewLimit() {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// 只更新当前样本角色的核准上限。
	a := f.q.Actor
	q := rolepolicy.Query{TenantID: a.TenantID, UserID: a.UserID, RoleID: f.first, BookIDs: []int64{a.BookID}, At: f.q.At.Add(time.Second), Reason: "两店核准"}
	rules := []rolepolicy.Rule{{BookID: a.BookID, ItemID: "view", ObjectIDs: []string{"east", "west"}, Until: q.At.Add(12 * time.Hour), SourceVersion: "v1"}}
	if err = rolepolicy.Apply(f.ctx, tx, q, rules); err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	f.q.At = q.At.Add(time.Second)
}

// previewBook 仅为独立计时测试提供选择代次，实际切账由服务用例覆盖。
type previewBook int64

// Current 单一已选账套。
func (b previewBook) Current(id int64) bool { return int64(b) == id }

// Revision 计时中账户代次不变。
func (b previewBook) Revision() uint64 { return uint64(b) }

// TestORG01TransactionExpiry 只对角色预览缓存使用测试包虚拟计时，保持生产时钟不变。
func TestORG01TransactionExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := roles.New(nil)
		actor := roles.Actor{TenantID: 1, UserID: 1, MembershipID: 1, Epoch: 1, Choice: previewBook(1), BookID: 1, RequireShared: true, SelectionEnabled: true}
		if err := store.ReviewEditor(actor, "same", false); err != nil {
			t.Fatal(err)
		}
		// 同一真实缓存判定，核对有效边界两侧。
		time.Sleep(10*time.Minute - time.Nanosecond)
		if err := store.ReviewEditor(actor, "same", true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Nanosecond)
		if err := store.ReviewEditor(actor, "same", true); err != roles.ErrConflict {
			t.Fatal("十分钟后仍能办理", err)
		}
	})
}
