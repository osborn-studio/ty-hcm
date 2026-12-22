// 执行指令持久化适配器的创建、回读和约束测试。
package flowstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 为每个用例提供独立的单连接内存库。
type fixture struct {
	ctx context.Context // 系统查看器上下文。
	db  *ent.Client     // 隔离 Ent 客户端。
}

// inputChange 表示对合法创建输入的一项破坏。
type inputChange func(*NewExecution)

// testNow 返回不含单调时钟的合成业务时刻。
func testNow() time.Time {
	return time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
}

// setup 建立仅属于当前测试的 SQLite 数据库。
func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	return &fixture{ctx: viewer.NewSystemViewerContext(t.Context()), db: client}
}

// readyValue 构造一条具备完整不可变依据的待执行指令。
func readyValue() flow.Execution {
	identity := flow.Effect{TenantID: 1, BookID: 2, InstructionKey: "instruction", HandlerCode: "move",
		EffectKey: "duty", InputDigest: strings.Repeat("1", 64)}
	return flow.Execution{Identity: identity, State: "READY", Version: 1, DueAt: testNow(), InitiatorKey: "person"}
}

// newInput 构造合法的创建参数。
func newInput() NewExecution {
	return NewExecution{RevisionID: 11, InitiatorBindingID: 12, OwnerMemberID: 13, ExecutorKey: "executor", Value: readyValue()}
}

// begin 在当前内存库中开启真实事务。
func begin(t *testing.T, f *fixture) *ent.Tx {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

// withTx 在同一会话事务中执行行为并提交。
func withTx(t *testing.T, f *fixture, action func(*ent.Tx)) {
	t.Helper()
	tx := begin(t, f)
	defer func() { _ = tx.Rollback() }()
	action(tx)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// requireError 核对公开业务错误。
func requireError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("期望错误 %v，实际 %v", want, err)
	}
}

// requireExecution 逐项核对当前执行值及时刻语义。
func requireExecution(t *testing.T, got, want flow.Execution) {
	t.Helper()
	if !got.DueAt.Equal(want.DueAt) {
		t.Fatalf("生效时刻不一致：%v != %v", got.DueAt, want.DueAt)
	}
	want.DueAt = got.DueAt
	if got != want {
		t.Fatalf("执行值不一致：%#v != %#v", got, want)
	}
}

// TestCreateRead 创建后完整回读指令，自然人键采用调用方核实值。
func TestCreateRead(t *testing.T) {
	f, in := setup(t), newInput()
	var row *ent.HcmExecution
	withTx(t, f, func(tx *ent.Tx) {
		var err error
		row, err = Create(f.ctx, tx, in)
		if err != nil {
			t.Fatal(err)
		}
		checkCreatedRow(t, row, in)
	})
	got, err := Read(row, "verified-person")
	if err != nil {
		t.Fatal(err)
	}
	want := in.Value
	want.InitiatorKey = "verified-person"
	requireExecution(t, got, want)
}

// checkCreatedRow 核对初始版本、尝试次数和全部不可变字段。
func checkCreatedRow(t *testing.T, row *ent.HcmExecution, in NewExecution) {
	t.Helper()
	k := in.Value.Identity
	if row.RevisionID != in.RevisionID || row.InitiatorBindingID != in.InitiatorBindingID || row.OwnerMemberID != in.OwnerMemberID ||
		row.ExecutorKey != in.ExecutorKey || row.TenantID != int64(k.TenantID) || row.BookID != k.BookID || row.InstructionKey != k.InstructionKey ||
		row.HandlerCode != k.HandlerCode || row.EffectKey != k.EffectKey || row.InputDigest != k.InputDigest {
		t.Fatalf("不可变依据保存不完整：%#v", row)
	}
	if row.State != "READY" || row.Version != 1 || row.AttemptNo != 0 || !row.DueAt.Equal(in.Value.DueAt) || row.FinishedAt != nil {
		t.Fatalf("初始执行状态错误：%#v", row)
	}
}

// requiredFieldChanges 列出创建所需的重要字段缺件。
func requiredFieldChanges() map[string]inputChange {
	return map[string]inputChange{
		"修订": func(in *NewExecution) { in.RevisionID = 0 }, "发起身份": func(in *NewExecution) { in.InitiatorBindingID = 0 },
		"责任成员": func(in *NewExecution) { in.OwnerMemberID = 0 }, "执行身份": func(in *NewExecution) { in.ExecutorKey = " " },
		"企业": func(in *NewExecution) { in.Value.Identity.TenantID = 0 }, "账套": func(in *NewExecution) { in.Value.Identity.BookID = 0 },
		"指令号": func(in *NewExecution) { in.Value.Identity.InstructionKey = "" }, "处理方": func(in *NewExecution) { in.Value.Identity.HandlerCode = "" },
		"义务": func(in *NewExecution) { in.Value.Identity.EffectKey = "" }, "摘要": func(in *NewExecution) { in.Value.Identity.InputDigest = "bad" },
		"生效时刻": func(in *NewExecution) { in.Value.DueAt = time.Time{} }, "发起人": func(in *NewExecution) { in.Value.InitiatorKey = "" },
	}
}

// initialStateChanges 列出不允许作为新建指令的状态和结果。
func initialStateChanges() map[string]inputChange {
	return map[string]inputChange{
		"状态": func(in *NewExecution) { in.Value.State = "CHECKING" }, "版本": func(in *NewExecution) { in.Value.Version = 2 },
		"尝试": func(in *NewExecution) { in.Value.AttemptNo = 1 }, "终止": func(in *NewExecution) { in.Value.TerminateCommandID = 1 },
		"回执": func(in *NewExecution) { in.Value.ReceiptKey = "receipt" }, "事实": func(in *NewExecution) { in.Value.ResultRef = "fact" },
		"证据": func(in *NewExecution) { in.Value.EvidenceRef = "proof" }, "原因": func(in *NewExecution) { in.Value.IssueCode = "issue" },
	}
}

// rejectCreateInputs 逐项确认缺件或非法初始值不会落库。
func rejectCreateInputs(t *testing.T, changes map[string]inputChange) {
	t.Helper()
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f, in := setup(t), newInput()
			change(&in)
			withTx(t, f, func(tx *ent.Tx) {
				row, err := Create(f.ctx, tx, in)
				if row != nil {
					t.Fatalf("非法输入创建了记录：%#v", row)
				}
				requireError(t, err, flow.ErrInvalid)
			})
		})
	}
}

// TestCreateRejectsRequiredFields 重要字段缺失必须拒绝。
func TestCreateRejectsRequiredFields(t *testing.T) {
	rejectCreateInputs(t, requiredFieldChanges())
}

// TestCreateRejectsInitialResults 新记录不得夹带尝试、终止或回执结果。
func TestCreateRejectsInitialResults(t *testing.T) {
	rejectCreateInputs(t, initialStateChanges())
}

// TestCreateConstraint 数据库唯一约束错误保持原样返回。
func TestCreateConstraint(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		if _, err := Create(f.ctx, tx, in); err != nil {
			t.Fatal(err)
		}
		duplicate := newInput()
		duplicate.RevisionID++
		row, err := Create(f.ctx, tx, duplicate)
		if row != nil || !ent.IsConstraintError(err) {
			t.Fatalf("未透传唯一约束错误：%#v, %v", row, err)
		}
	})
}

// TestReadInput 空调用方身份、空行和空事务必须明确拒绝。
func TestReadInput(t *testing.T) {
	f := setup(t)
	_, err := Read(nil, "person")
	requireError(t, err, flow.ErrInvalid)
	_, err = Read(&ent.HcmExecution{}, "")
	requireError(t, err, flow.ErrInvalid)
	_, err = Create(f.ctx, nil, newInput())
	requireError(t, err, flow.ErrInvalid)
}
