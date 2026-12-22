// 立项后仅能按原版文件和原有处理证据恢复。
package perstore

import (
	"strings"
	"testing"
	"time"
)

// TestPERBatchStoreLease 未核清的过期任务不能重新发起。
func TestPERBatchStoreLease(t *testing.T) {
	now := time.Now()
	later := now.Add(time.Second)
	for _, r := range []struct {
		state          string
		until          *time.Time
		evidence, want string
	}{
		// 在途、过期和终态分别处理。
		{"RECEIVED", nil, "", "START"}, {"CHECKING", &later, "", "BUSY"}, {"PROCESSING", &now, "", "VERIFY"},
		{"PROCESSING", &now, "UNKNOWN", "VERIFY"}, {"PROCESSING", &now, "APPLIED", "ADOPT"},
		{"CHECKING", &now, "VERIFIED_EMPTY", "RESUME"}, {"WAITING", nil, "", "READ"}, {"FAILED", nil, "", "READ"},
		{"EXPIRED", nil, "", "READ"}, {"COMPLETED", nil, "", "READ"}} {
		if got, err := BatchLease(r.state, r.until, now, r.evidence); err != nil || got != r.want {
			t.Fatal("处理裁决不符", r.state, r.evidence, got, err)
		}
	}
}

// TestPERBatchStoreInvalidLease 错误状态与伪造依据均不可放行。
func TestPERBatchStoreInvalidLease(t *testing.T) {
	now := time.Now()
	if _, err := BatchLease("PROCESSING", nil, now, ""); err == nil {
		t.Fatal("无租期")
	}
	if _, err := BatchLease("PROCESSING", &now, now, "fake"); err == nil {
		t.Fatal("无证据")
	}
	if _, err := BatchLease("RECEIVED", nil, time.Time{}, ""); err == nil {
		t.Fatal("无观察时间")
	}
}

// TestPERBatchStoreReference 每个边界都是独立的版本条件。
func TestPERBatchStoreReference(t *testing.T) {
	v := BatchReference{Tenant: 1, Book: 1, Batch: 3, File: 4, Version: "v1", Snapshot: 2, Digest: strings.Repeat("a", 64), Scope: strings.Repeat("b", 64)}
	if err := MatchBatchReference(v, v); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*BatchReference){
		func(p *BatchReference) { p.Tenant++ }, func(p *BatchReference) { p.Book++ }, func(p *BatchReference) { p.Batch++ },
		func(p *BatchReference) { p.File++ }, func(p *BatchReference) { p.Version = "v2" }, func(p *BatchReference) { p.Snapshot++ },
		func(p *BatchReference) { p.Scope = v.Digest }, func(p *BatchReference) { p.Digest = v.Scope }} {
		// 不改变首次受理值。
		actual := v
		change(&actual)
		if err := MatchBatchReference(v, actual); err == nil {
			t.Fatal("漂移未拒绝")
		}
	}
}
