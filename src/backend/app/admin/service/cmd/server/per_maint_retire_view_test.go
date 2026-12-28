// 已退役旧版的只读回读：显示已退役、不报错、不追加历史；显式执行才拒绝重复。
package main

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestMaintKeyRetireReadOnlyShowsRetired 已退役旧版的只读盘点回读已退役且不报错。
func TestMaintKeyRetireReadOnlyShowsRetired(t *testing.T) {
	s := newG2State(t, "ID", 2)
	s.resealAll(t)
	s.assertCheckerRetires(t)
	// 不带执行开关的只读盘点沿用原退役输入，只回读状态。
	ready := map[string]string{"PLAT_PER_KEYS_FILE": s.secrets.keyFile}
	out, err := s.call(runKeyRetire, s.retireInput(s.f.checker, true), s.f.checkerPwd, ready)
	var got keyRetireReceipt
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || !got.Retired || got.Executed {
		t.Fatalf("已退役旧版只读盘点未显示已退役：%v %s", err, out)
	}
	// 只读回读不得追加退役历史或改动任务。
	if countEvents(t, s.f, "PER_RETIRE") != 1 || !taskReady(t, s.f, s.jobID) {
		t.Fatal("只读回读改写了退役历史或任务")
	}
}

// TestMaintKeyRetireRepeatStillRefused 已退役旧版带执行开关重跑仍拒绝且不追加历史。
func TestMaintKeyRetireRepeatStillRefused(t *testing.T) {
	s := newG2State(t, "ID", 2)
	s.resealAll(t)
	s.assertCheckerRetires(t)
	// 执行开关打开时，同一输入必须被拒绝，不能再次进入退役路径。
	if _, err := s.call(runKeyRetire, s.retireInput(s.f.checker, true), s.f.checkerPwd, s.env); !errors.Is(err, errMaintGate) {
		t.Fatalf("已退役旧版带执行开关仍被接受：%v", err)
	}
	if countEvents(t, s.f, "PER_RETIRE") != 1 || !taskReady(t, s.f, s.jobID) {
		t.Fatal("重复退役追加了历史或破坏任务")
	}
}
