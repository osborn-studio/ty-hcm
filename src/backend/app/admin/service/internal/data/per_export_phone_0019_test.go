// 使用真实隔离事务、合成密钥和独立工作用途核实名册批量读取，不输出任何号码。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/roles"
)

// export19 保留原批、两份资料以及按行独立授予的导出范围。
type export19 struct {
	ctx     context.Context         // 受控事务的测试身份。
	repo    SecretRepo              // 当前用户的资料仓储。
	batch   *ent.HcmPerBatch        // 真实持久批次。
	rows    []ExportPhoneRow        // 两个不同工作。
	allowed map[ExportPhoneRow]bool // 当前授予的范围。
	checks  int                     // 实际批量查权次数。
}

// phones19 隔离库原用户为 7、真实人员绑定为 9。
func phones19(t *testing.T) *export19 {
	t.Helper()
	db, ctx := db19(t)
	keys := keys19("PHONE", "ID", "CARD")
	defer clear(keys)
	f := &export19{ctx: ctx, repo: repo19(t, db, keys), allowed: map[ExportPhoneRow]bool{}}
	// 先受理合成导出命令，真实批次不得借用其他用途的指令。
	cmd := db.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("user:7:member:3:epoch:1").SetActionCode("PER_EXPORT").
		SetObjectKey("roster").SetRequestKey("export").SetRequestDigest(strings.Repeat("b", 64)).SetTraceID("export").SetOutcome("ACCEPTED").SetResultRef("EXPORT").SaveX(ctx)
	f.batch = db.HcmPerBatch.Create().SetTenantID(1).SetBookID(2).SetKind("EXPORT").SetOwnerID(7).SetBindingID(9).SetCommandID(cmd.ID).
		SetSnapshotVersion(7).SetScopeDigest(strings.Repeat("a", 64)).SetDigest(strings.Repeat("b", 64)).SetCriteria([]byte(`{"version":1}`)).
		SetState("PROCESSING").SetLeaseUntil(time.Now().Add(time.Minute)).SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	// 两份均是当前手机号，不能依赖人员标识的相对次序。
	f.rows = []ExportPhoneRow{f.phone(t, 17, "00000001017"), f.phone(t, 12, "00000001012")}
	f.allowed[f.rows[0]], f.allowed[f.rows[1]] = true, true
	f.repo.AuthorizeExport = f.authorize
	return f
}

// phone 与采用流程一致地把资料现值与本工作、公司、用途及密文关联。
func (f *export19) phone(t *testing.T, person int64, value string) ExportPhoneRow {
	t.Helper()
	tx := f.tx(t)
	defer cleanup.Finish(tx.Rollback)
	use := use19()
	use.Person, use.Case = person, 0
	work := person + 200
	use.Scope = fmt.Sprintf("profile:%d:PHONE", work)
	ref, err := f.repo.Write(f.ctx, tx, SecretWrite{Use: use, Item: "PHONE", Plain: []byte(value)})
	if err != nil {
		t.Fatal(err)
	}
	// 从本次实际写入的资料版定位，不拼接其他工作的时间区间。
	p := tx.HcmPerProfile.Create().SetTenantID(1).SetFieldCode("PHONE").SetPersonID(person).SetEdition(3).
		SetActiveFrom(time.Now().Add(-time.Minute)).SetCommandID(3).SetSecretID(ref.ID).SaveX(f.ctx)
	tx.HcmPerRetention.Update().Where(u.SecretID(ref.ID)).SetEmploymentID(work).SetProfileID(p.ID).ExecX(f.ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return ExportPhoneRow{Ref: ref, Person: person, Work: work, Company: use.Company, Profile: p.ID, Edition: p.Edition, Version: p.Version}
}

// authorize 本次只返回锁内本批仍获完整导出权限的原行。
func (f *export19) authorize(_ context.Context, tx *ent.Tx, q PhoneExportCheck) (map[ExportPhoneRow]bool, error) {
	f.checks++
	if q.Purpose != "EXPORT" || q.Binding != 9 || q.Batch != f.batch.ID || q.Version != f.batch.Version || q.Snapshot != 7 ||
		q.Scope != f.batch.ScopeDigest || !roles.HoldsPersonnel(tx, q.Actor, q.Batch) {
		return nil, roles.ErrForbidden
	}
	allowed := map[ExportPhoneRow]bool{}
	for _, row := range q.Rows {
		allowed[row] = f.allowed[row]
	}
	return allowed, nil
}

// tx 每次使用新的连接事务，回滚由具体调用方负责。
func (f *export19) tx(t *testing.T) *ent.Tx {
	t.Helper()
	tx, err := f.repo.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

// locked 从真实持久批号和原账号取得后台锁。
func (f *export19) locked(t *testing.T) *ent.Tx {
	t.Helper()
	tx := f.tx(t)
	_, err := roles.LockPersonnelJob(f.ctx, tx, f.batch, func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{7}, nil })
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

// TestPER0019ExportBatch 批量取号在原事务内只记一条不带号码的汇总查阅。
func TestPER0019ExportBatch(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	previous := log.Writer()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if err != nil || f.checks != 1 || len(out) != 2 || !bytes.Equal(out[0].Bytes(), []byte("00000001017")) || !bytes.Equal(out[1].Bytes(), []byte("00000001012")) {
		t.Fatal("没有按原行和实际授权返回本批两个完整号码")
	}
	// 外部连接还不能读到未提交的查阅。
	f.audit(t, tx, out, logs.String())
	if f.repo.DB.HcmEvent.Query().ExistX(f.ctx) || tx.Commit() != nil || f.repo.DB.HcmEvent.Query().CountX(f.ctx) != 1 {
		t.Fatal("查阅未随原事务一起提交")
	}
	if len(out[0].Bytes()) != 0 || len(out[1].Bytes()) != 0 {
		t.Fatal("事务结束后仍保留原文")
	}
}

// audit 按查阅任务记录用户、绑定、用途和数量，不用逐件审批外键代替导出批号。
func (f *export19) audit(t *testing.T, tx *ent.Tx, out []ExportPhoneValue, logs string) {
	t.Helper()
	event := tx.HcmEvent.Query().OnlyX(f.ctx)
	var detail struct {
		Purpose                       string // 固定导出用途。
		Batch, Version, Rows, Granted int64  // 实际批次、版和核准数量。
	}
	if json.Unmarshal(event.Details, &detail) != nil || event.ActorKey != "user:7:binding:9" || event.EventCode != "PER_EXPORT_READ" ||
		detail.Batch != f.batch.ID || detail.Version != f.batch.Version || detail.Purpose != "EXPORT" || detail.Rows != 2 || detail.Granted != 2 {
		t.Fatal("汇总查阅缺少原任务、本人或访问数量")
	}
	// 捕获序列化和常见打印路径。
	encoded, err := json.Marshal(out)
	text := fmt.Sprintf("%v %#v %s %s %s", out, out, encoded, event.String(), logs)
	if err != nil || string(encoded) != "[{},{}]" || strings.Contains(text, "000000010") {
		t.Fatal("号码进入日志、序列化结果或审计")
	}
}

// TestPER0019ExportLock 无锁、上下文事务不符、另一事务、过期批号都必须先拒绝。
func TestPER0019ExportLock(t *testing.T) {
	f := phones19(t)
	unheld := f.tx(t)
	defer cleanup.Finish(unheld.Rollback)
	held := f.locked(t)
	defer cleanup.Finish(held.Rollback)
	f.deny(t, f.ctx, unheld)
	f.deny(t, ent.NewTxContext(f.ctx, unheld), held)
	f.batch.Version++
	f.deny(t, f.ctx, held)
	if f.checks != 0 || held.HcmEvent.Query().ExistX(f.ctx) {
		t.Fatal("事务或批次不符仍进入授权和查阅")
	}
}

// deny 断言整笔非法调用没有交出任何一行。
func (f *export19) deny(t *testing.T, ctx context.Context, tx *ent.Tx) {
	t.Helper()
	out, err := f.repo.ExportPhones(ctx, tx, f.batch, f.rows)
	if err == nil || len(out) != 0 {
		t.Fatal("非法导出上下文取得了资料")
	}
}
