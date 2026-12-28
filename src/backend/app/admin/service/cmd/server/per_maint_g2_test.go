// 密钥维护的只读盘点、分批续跑、核账拒绝和同一自然人自核拒绝。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// g2State 保存一份可复用的密钥重封和退役测试现场。
type g2State struct {
	t       *testing.T        // 当前用例。
	f       *maintFixture     // 隔离夹具。
	secrets seededSecrets     // 两版密钥和旧版密文。
	jobID   int64             // 登记的退钥任务。
	item    string            // 资料用途。
	env     map[string]string // 执行环境。
}

// newG2State 建立带两件旧版密文和登记任务的现场。
func newG2State(t *testing.T, item string, count int) g2State {
	t.Helper()
	f := newMaintFixture(t)
	secrets := f.seedOldSecrets(t, item, count)
	jobID := f.seedRetireTask(t, item, 1, f.preparerID)
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	env := map[string]string{"PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}
	return g2State{t: t, f: f, secrets: secrets, jobID: jobID, item: item, env: env}
}

// resealInput 构造本轮重封输入。
func (s g2State) resealInput(batch int) keyResealInput {
	return keyResealInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "reseal-1", TenantID: s.f.tenantID,
		Item: s.item, OldVersion: 1, BatchSize: batch}
}

// retireInput 构造指定账号的退役输入。
func (s g2State) retireInput(op maintOperator, verified bool) keyRetireInput {
	return keyRetireInput{Username: op.Username, BookID: s.f.bookID, RequestKey: "retire-" + op.Username, TenantID: s.f.tenantID,
		Item: s.item, OldVersion: 1, Backup: backupInput{Verified: verified, TenantID: s.f.tenantID, Item: s.item, OldVersion: 1, EvidenceRef: "backup-check-1"}}
}

// call 在指定账号口令下运行一条维护命令。
func (s g2State) call(fn func(context.Context, *localdb.Database, maintIO) error, input any, password string, env map[string]string) (string, error) {
	return runMaintCommand(s.t, s.f.db, maintCall{fn: fn, input: input, password: password, env: env})
}

// resealOnce 运行一次重封并解出回执。
func (s g2State) resealOnce(t *testing.T, requestKey string, batch int) keyResealReceipt {
	t.Helper()
	in := s.resealInput(batch)
	in.RequestKey = requestKey
	out, err := s.call(runKeyReseal, in, s.f.preparerPwd, s.env)
	var got keyResealReceipt
	if err != nil || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("重封回执异常：%v %s", err, out)
	}
	return got
}

// assertResealDryRun 默认只读列出与退钥同口径的待重封数量且不写历史。
func (s g2State) assertResealDryRun(t *testing.T) {
	t.Helper()
	out, err := s.call(runKeyReseal, s.resealInput(1), s.f.preparerPwd, map[string]string{"PLAT_PER_KEYS_FILE": s.secrets.keyFile})
	var dry keyResealReceipt
	// 只读盘点不得产生写路径或历史。
	if err != nil || json.Unmarshal([]byte(out), &dry) != nil || dry.Executed || dry.Pending.Inline != 2 || dry.Pending.NoSuccessor != 1 {
		t.Fatalf("只读盘点回执异常：%s %v", out, err)
	}
	if countRowsVersion(t, s.f, 1) != 2 || countEvents(t, s.f, "PER_RESEAL") != 0 {
		t.Fatal("未显式执行仍重封或记历史")
	}
}

// resealAll 把全部旧版库内件一次重封完。
func (s g2State) resealAll(t *testing.T) {
	t.Helper()
	if got := s.resealOnce(t, "reseal-all", 10); !got.Done || countRowsVersion(t, s.f, 1) != 0 {
		t.Fatal("全部重封未完成")
	}
}

// assertSelfRetireRefused 准备人启用完整备份确认也不能自核退役。
func (s g2State) assertSelfRetireRefused(t *testing.T) {
	t.Helper()
	if _, err := s.call(runKeyRetire, s.retireInput(s.f.preparer, true), s.f.preparerPwd, s.env); !errors.Is(err, errMaintSamePerson) {
		t.Fatalf("同一人自核未被拒绝：%v", err)
	}
	if countEvents(t, s.f, "PER_RETIRE") != 0 || !taskReady(t, s.f, s.jobID) {
		t.Fatal("自核失败仍退役或改写任务")
	}
}

// assertBackupRefused 核对人核账不符时拒绝退役。
func (s g2State) assertBackupRefused(t *testing.T) {
	t.Helper()
	if _, err := s.call(runKeyRetire, s.retireInput(s.f.checker, false), s.f.checkerPwd, s.env); !errors.Is(err, errMaintGate) {
		t.Fatalf("核账不符未被拒绝：%v", err)
	}
	if countEvents(t, s.f, "PER_RETIRE") != 0 {
		t.Fatal("核账不符仍登记退役")
	}
}

// assertCheckerRetires 独立核对人核账通过后卸载旧钥并登记历史。
func (s g2State) assertCheckerRetires(t *testing.T) {
	t.Helper()
	out, err := s.call(runKeyRetire, s.retireInput(s.f.checker, true), s.f.checkerPwd, s.env)
	var retired keyRetireReceipt
	if err != nil || json.Unmarshal([]byte(out), &retired) != nil || !retired.Retired || retired.Pending.Inline != 0 {
		t.Fatalf("退役回执异常：%s %v", out, err)
	}
	if countEvents(t, s.f, "PER_RETIRE") != 1 || !taskReady(t, s.f, s.jobID) {
		t.Fatal("独立核对未登记退役历史或破坏任务")
	}
	assertNoSecretHistory(t, s.f, s.f.checkerPwd, s.secrets.oldPlain)
}

// TestMaintKeyResealBatches 默认只读列数量，显式开关分批续跑且历史不含密钥原文。
func TestMaintKeyResealBatches(t *testing.T) {
	s := newG2State(t, "ID", 2)
	s.assertResealDryRun(t)
	// 第一批只处理一件并给出续跑游标。
	first := s.resealOnce(t, "reseal-1", 1)
	if !first.Executed || first.Resealed != 1 || first.Done || first.NextAfterID == 0 || countRowsVersion(t, s.f, 1) != 1 {
		t.Fatalf("第一批回执异常：%+v", first)
	}
	// 第二批从头重扫也能跳过已换版记录继续完成。
	second := s.resealOnce(t, "reseal-2", 1)
	if second.Resealed != 1 || !second.Done || countRowsVersion(t, s.f, 1) != 0 || countRowsVersion(t, s.f, 2) != 2 {
		t.Fatalf("续跑未完成全部重封：%+v", second)
	}
	assertNoSecretHistory(t, s.f, s.f.preparerPwd, s.secrets.oldPlain)
}

// TestMaintKeyRetireGuards 同一人自核和核账不符都拒绝，独立核对成功才退役。
func TestMaintKeyRetireGuards(t *testing.T) {
	s := newG2State(t, "ID", 2)
	s.resealAll(t)
	// 准备人、核账不符和独立核对按顺序验证。
	s.assertSelfRetireRefused(t)
	s.assertBackupRefused(t)
	s.assertCheckerRetires(t)
	assertNoSecretHistory(t, s.f, s.f.preparerPwd, s.secrets.oldPlain)
}

// TestMaintKeyRetireNeedsInlineClear 库内旧版未清完时就拒绝退役。
func TestMaintKeyRetireNeedsInlineClear(t *testing.T) {
	s := newG2State(t, "ID", 2)
	// 既使备份核对完整，库内存量也由 Retire 独占核验阻断。
	if _, err := s.call(runKeyRetire, s.retireInput(s.f.checker, true), s.f.checkerPwd, s.env); err == nil {
		t.Fatal("库内旧版未清仍退役")
	}
	if countEvents(t, s.f, "PER_RETIRE") != 0 || !taskReady(t, s.f, s.jobID) {
		t.Fatal("库存阻断仍留下退役历史")
	}
}

// countRowsVersion 统计当前密钥版本的密文行数。
func countRowsVersion(t *testing.T, f *maintFixture, version int32) int {
	t.Helper()
	n, err := f.db.Client.HcmPerSecret.Query().Where(s.KeyVersion(version)).Count(f.ctx)
	if err != nil {
		t.Fatal("统计密文版本失败")
	}
	return n
}

// countEvents 统计受控维护事件数量。
func countEvents(t *testing.T, f *maintFixture, action string) int {
	t.Helper()
	n, err := f.db.Client.HcmEvent.Query().Where(e.EventCode(action)).Count(f.ctx)
	if err != nil {
		t.Fatal("统计维护历史失败")
	}
	return n
}

// taskReady 确认合成任务仍为原登记状态。
func taskReady(t *testing.T, f *maintFixture, id int64) bool {
	t.Helper()
	row, err := f.db.Client.HcmExecution.Get(f.ctx, id)
	return err == nil && row.State == "READY"
}

// assertNoSecretHistory 维护历史不得包含口令、密钥或合成原值。
func assertNoSecretHistory(t *testing.T, f *maintFixture, password string, plains []string) {
	t.Helper()
	rows, err := f.db.Client.HcmEvent.Query().All(f.ctx)
	if err != nil {
		t.Fatal("读取维护历史失败")
	}
	// 逐条序列化历史，确认不含任何受控凭据或合成正文。
	for _, row := range rows {
		body, _ := json.Marshal(row)
		if bytes.Contains(body, []byte(password)) || bytes.Contains(body, []byte("SealKey")) || bytes.Contains(body, []byte("MatchKey")) {
			t.Fatal("维护历史泄露口令或密钥")
		}
		for _, plain := range plains {
			if bytes.Contains(body, []byte(plain)) {
				t.Fatal("维护历史泄露资料原值")
			}
		}
	}
}
