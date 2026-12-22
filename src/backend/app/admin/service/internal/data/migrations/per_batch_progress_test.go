// 模拟重启后，仅根据原命令、身份和持久化业务事实回读办理进度。
package migrations

import (
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	// 复用人事仓储和事务清理。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"
)

// TestPERBatchStoreProgress 相同命令只读回原进度，期限届满也不得盲目重放。
func TestPERBatchStoreProgress(t *testing.T) {
	db := perAccessDB(t)
	mustExec(t, db, batchRow+batchOne)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	q := perstore.BatchScope{Tenant: 1, Book: 1, Owner: 1, Binding: 1, Member: 11, Command: 1, Digest: strings.Repeat("a", 64), At: time.Now()}
	checkProgress(t, client, q, "START")
	// 处理进度已经变化，租期内重复请求仍返回当前工作。
	mustExec(t, db, "UPDATE hcm_per_batch SET state='PROCESSING',lease_until=now()+interval '1 hour',version=2 WHERE id=71")
	checkProgress(t, client, q, "BUSY")
	q.At = q.At.Add(2 * time.Hour)
	checkProgress(t, client, q, "VERIFY")
	seedAcceptedGroup(t, db)
	checkProgress(t, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))), q, "ADOPT")
	q.Book = 2
	checkProgress(t, client, q, "")
}

// seedAcceptedGroup 组与产物已经受理，原任务在记录最终结果前中断。
func seedAcceptedGroup(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_group(id,tenant_id,book_id,batch_id,group_key,digest,state,case_id,revision_id,selected_at)
 VALUES (75,1,1,71,'g1',repeat('b',64),'ACCEPTED',1,1,now());
 INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,expires_at)
 VALUES(76,1,1,71,'REPORT',21,'v1',repeat('b',64),'{"version":1,"count":1}','READY',now()+interval '1 day')`)
}

// checkProgress 每次只从同一事务读回核准结果，失败不得暴露旧进度。
func checkProgress(t *testing.T, client *ent.Client, q perstore.BatchScope, want string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := client.Tx(ctx)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 无权时不能回读部分结果。
	got, err := q.Progress(ctx, tx)
	if want == "" {
		if err == nil || got.ID != 0 {
			t.Fatal("失权仍可读取")
		}
		return
	}
	if err != nil || got.ID != 71 || got.Decision != want {
		t.Fatal("原任务裁决不符", want, got, err)
	}
	// 已受理的结果必须能从新连接回查。
	if want == "ADOPT" && (got.Accepted != 1 || got.Files != 1) {
		t.Fatal("遗漏原结果")
	}
}

// TestPERBatchStoreBinding 原人换绑、成员失效或换内容不能取得受理结果。
func TestPERBatchStoreBinding(t *testing.T) {
	db := perAccessDB(t)
	mustExec(t, db, batchRow+batchOne)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	q := perstore.BatchScope{Tenant: 1, Book: 1, Owner: 1, Binding: 1, Member: 11, Command: 1, Digest: strings.Repeat("a", 64), At: time.Now()}
	checkProgress(t, client, q, "START")
	q.Digest = strings.Repeat("b", 64)
	checkProgress(t, client, q, "")
	q.Digest = strings.Repeat("a", 64)
	// 另一位有效成员也不能借用。
	q.Member = 12
	checkProgress(t, client, q, "")
	q.Member = 11
	mustExec(t, db, "UPDATE hcm_person_binding SET ended_at=now(),version=version+1 WHERE id=1")
	q.At = time.Now()
	checkProgress(t, client, q, "")
}
