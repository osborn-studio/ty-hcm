// 同请求号并发重跑的互斥用例：只有一路处理，历史只记一次，其余回放同一回执。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"sync"
	"testing"

	"go-wind-admin/app/admin/service/internal/localdb"
)

// maintOutcome 保存一路并发维护命令的输出和错误。
type maintOutcome struct {
	stdout string // 标准输出回执。
	err    error  // 命令错误。
}

// runMaintParallel 用同一私有输入文件并发运行一条维护命令，口令只走各自的无回显管道。
func runMaintParallel(t *testing.T, db *localdb.Database, call maintCall, workers int) []maintOutcome {
	t.Helper()
	path := writeMaintInput(t, call.input)
	values := map[string]string{"PLAT_PER_TRIAL_FILE": path, "PLAT_PER_TRANSFER_FILE": path,
		"PLAT_PER_RESEAL_FILE": path, "PLAT_PER_RETIRE_FILE": path}
	for k, v := range call.env {
		values[k] = v
	}
	// 材料根目录与串行调用一致，只在测试协程里设置进程环境。
	if dir := values["PLAT_PER_MATERIAL_DIR"]; dir != "" {
		t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	}
	out := make([]maintOutcome, workers)
	var wg sync.WaitGroup
	// 各路只读同一环境表，输出和口令管道彼此独立。
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reader, writer, err := os.Pipe()
			if err != nil {
				out[i].err = err
				return
			}
			go writeMaintPassword(writer, call.password)
			var buf bytes.Buffer
			out[i].err = call.fn(t.Context(), db, maintIO{In: reader, Out: &buf, Env: func(k string) string { return values[k] }})
			_ = reader.Close()
			out[i].stdout = buf.String()
		}()
	}
	wg.Wait()
	return out
}

// assertSingleOutcome 要求每路都成功且回执逐字节相同，返回该回执。
func assertSingleOutcome(t *testing.T, outcomes []maintOutcome) string {
	t.Helper()
	for i, item := range outcomes {
		// 任一路报错或回执不同都说明并发重跑没有只记一次。
		if item.err != nil || item.stdout != outcomes[0].stdout {
			t.Fatalf("第 %d 路并发结果不同：%v %s", i, item.err, item.stdout)
		}
	}
	return outcomes[0].stdout
}

// TestMaintIdemConcurrentResealSameKey 同请求号并发重封只处理一批，历史只记一次。
func TestMaintIdemConcurrentResealSameKey(t *testing.T) {
	s := newG2State(t, "ID", 3)
	input := s.resealInput(1)
	input.RequestKey = "reseal-concurrent"
	outcomes := runMaintParallel(t, s.f.db, maintCall{fn: runKeyReseal, input: input, password: s.f.preparerPwd, env: s.env}, 4)
	// 回执必须声明只处理了一件，且还有两件留在旧版。
	var got keyResealReceipt
	if json.Unmarshal([]byte(assertSingleOutcome(t, outcomes)), &got) != nil || got.Resealed != 1 || got.Remaining != 2 || got.Done {
		t.Fatalf("并发重封回执异常：%+v", got)
	}
	// 只有一路进入写路径：旧版剩两件，历史只有一条开始和一条完成。
	if countRowsVersion(t, s.f, 1) != 2 || countRowsVersion(t, s.f, 2) != 1 || countEvents(t, s.f, maintResealAction) != 2 {
		t.Fatal("并发重封重复处理或重复登记历史")
	}
}

// TestMaintIdemConcurrentConversionSameKey 同清单并发迁出只处理一次，分件历史不重复。
func TestMaintIdemConcurrentConversionSameKey(t *testing.T) {
	s := newG1State(t)
	_, _, itemA := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-race-a"))
	_, _, itemB := s.addPiece(fileSeed{rowID: 85, fileID: 28, revisionID: 102, slot: "PER_b"}, []byte("synthetic-race-b"))
	input := s.transfer(itemA, itemB)
	outcomes := runMaintParallel(t, s.f.db, maintCall{fn: runConversionTransfer, input: input, password: s.f.preparerPwd, env: g1ExecEnv(s)}, 3)
	var got conversionTransferReceipt
	if json.Unmarshal([]byte(assertSingleOutcome(t, outcomes)), &got) != nil || len(got.Items) != 2 {
		t.Fatalf("并发迁出回执异常：%+v", got)
	}
	// 只有一路迁出：映射两件，请求级和分件历史各两条。
	if countTable(t, s.f, "hcm_per_archive_map") != 2 || countEvents(t, s.f, maintConversionRequestAction) != 2 ||
		countEvents(t, s.f, maintConversionTransferAction) != 2 {
		t.Fatal("并发迁出重复处理或重复登记历史")
	}
}
