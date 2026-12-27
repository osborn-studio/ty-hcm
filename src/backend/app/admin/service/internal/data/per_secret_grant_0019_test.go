// 查阅故障只检验安全类别和内存清除，不在失败信息包含资料原文。
package data

import (
	"bytes"
	"context"
	"errors"
	"log"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// TestPER0019GrantFailure 查看凭据插入失败不能放行。
func TestPER0019GrantFailure(t *testing.T) {
	ctx, r, _ := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic-failure"))
	// 在实际写入凭据入口模拟拒绝。
	seen := false
	r.DB.HcmPerViewLog.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			seen = true
			return nil, errors.New("synthetic-grant")
		})
	})
	denied19(t, ctx, r, q)
	if !seen || r.DB.HcmPerViewLog.Query().CountX(ctx) != 0 {
		t.Fatal("查看未拒绝或错误落库")
	}
}

// TestPER0019ClearPanic 提交异常时必须先清除尚未交付的缓冲区。
func TestPER0019ClearPanic(t *testing.T) {
	ctx, r, _ := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic-panic"))
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	panicGrant19(t, ctx, tx, q)
}

// panicGrant19 查看入库时突然失败。
func panicGrant19(t *testing.T, ctx context.Context, tx *ent.Tx, q SecretRead) {
	tx.OnCommit(func(ent.Committer) ent.Committer {
		return ent.CommitFunc(func(context.Context, *ent.Tx) error { panic("synthetic-panic") })
	})
	d := delivery{request: q, row: tx.HcmPerSecret.GetX(ctx, q.Ref.ID), scope: sumText([]byte("scope"))}
	testPanic19(t, ctx, tx, d)
	if tx.Rollback() != nil {
		t.Fatal("回滚失败")
	}
}

// testPanic19 直接观察尚未移交的测试缓冲区。
func testPanic19(t *testing.T, ctx context.Context, tx *ent.Tx, d delivery) {
	body := []byte("synthetic-panic")
	defer func() {
		if recover() == nil || !bytes.Equal(body, make([]byte, len(body))) {
			t.Fatal("异常未清空正文")
		}
	}()
	_, _ = d.commit(ctx, tx, tx.HcmPerRetention.Query().OnlyX(ctx), body)
}

// failResult19 模拟起始记录成功、结果无法被采集。
type failResult19 struct{ calls int } // 实际调用次数

// Write 仅第二次采集失败。
func (f *failResult19) Write(p []byte) (int, error) {
	f.calls++
	if f.calls > 1 {
		return 0, errors.New("synthetic-sink")
	}
	return len(p), nil
}

// TestPER0019Sink 末次安全记录失败不交付正文。
func TestPER0019Sink(t *testing.T) {
	ctx, r, _ := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic-payload"))
	out := &failResult19{}
	old := log.Writer()
	log.SetOutput(out)
	defer log.SetOutput(old)
	denied19(t, ctx, r, q)
	if out.calls != 2 {
		t.Fatal("记录次数异常")
	}
}

// TestPER0019NoConfiguration 仓储缺少密钥和用途搭配错误都不得读写。
func TestPER0019NoConfiguration(t *testing.T) {
	ctx, r, _ := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic-missing"))
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := SecretWrite{Use: use19(), Item: "ID", Plain: []byte("synthetic-missing")}
	if _, err = r.Write(ctx, tx, w); err == nil {
		t.Fatal("证件用途缺少类型")
	}
	// 调用时丢失密钥簿的路径也不能明文降级。
	r.Keys = nil
	w.Kind = "PASSPORT"
	if _, err = r.Write(ctx, tx, w); err == nil || tx.Rollback() != nil {
		t.Fatal("缺钥仍写入")
	}
	denied19(t, ctx, r, q)
}
