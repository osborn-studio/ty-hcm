// 租约到期只能逐组核对，原尝试没有结果也不能凭猜测重复受理。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// savedAttempt 模拟同批三个受理组各一行。
func savedAttempt(id int64) ImportCheckpoint {
	key := orgDigest("登记", id)
	digest := orgDigest("内容", id)
	r := perstore.ImportRef{Tenant: 1, Book: 2, Batch: 3, Group: id, Attempt: key, Key: key, Digest: digest}
	line := perstore.ImportRoute{Row: int(id) + 1, Book: 2, Origin: key}
	u := perstore.ImportGroup{Tenant: 1, Book: 2, Key: key, Digest: digest, Lines: []perstore.ImportRoute{line}, Hire: true}
	return ImportCheckpoint{State: "SELECTED", Attempt: perstore.ImportAttempt{Ref: r, Unit: u, Items: map[int]int64{line.Row: id}}}
}

// originalDraft 本次已收的真实草稿引用，不代表正式入职。
func originalDraft(c ImportCheckpoint) perstore.ImportReceipt {
	a := c.Attempt
	mirror := perstore.ImportMirror{Attempt: a.Ref.Attempt, Command: 11, CommandBook: 2, CommandCase: 5, Revision: 6, RevisionBook: 2, RevisionCase: 5, Use: "DRAFT"}
	route := a.Unit.Lines[0]
	link := perstore.ImportLink{Ref: a.Ref, Item: a.Items[route.Row], Route: route, Mirror: mirror}
	return perstore.ImportReceipt{Ref: a.Ref, Case: 5, Revision: 6, State: "ACCEPTED", Lines: []perstore.ImportLink{link}}
}

// pausedImport 一批包含命令已收、明确未收和未知三种情况。
func pausedImport(t *testing.T, at time.Time) ImportRecovery {
	t.Helper()
	groups := []ImportCheckpoint{savedAttempt(1), savedAttempt(2), savedAttempt(3)}
	r := ImportRecovery{Lease: perstore.ImportLease{State: "PROCESSING", First: at.Add(-time.Hour), Until: &at}, Groups: groups}
	r.Lookup = func(refs []perstore.ImportRef) (map[string]perstore.ImportReceipt, error) {
		if len(refs) != 3 {
			t.Fatal("必须整批查原命令")
		}
		return map[string]perstore.ImportReceipt{refs[0].Attempt: originalDraft(groups[0]), refs[1].Attempt: {Ref: refs[1], State: "VERIFIED_EMPTY"}}, nil
	}
	return r
}

// TestPER0058Resume 先一次查证，只有查明未收的人组可以复核后续办。
func TestPER0058Resume(t *testing.T) {
	at := time.Unix(1800000000, 0)
	r := pausedImport(t, at)
	calls := 0
	// 仅对第二组再次核权。
	r.Check = func(refs []perstore.ImportRef) (map[string]bool, error) {
		calls++
		if len(refs) != 1 || refs[0] != r.Groups[1].Attempt.Ref {
			t.Fatal("错组续办")
		}
		return map[string]bool{refs[0].Attempt: true}, nil
	}
	steps, err := r.Recover(at)
	if err != nil || calls != 1 || len(steps) != 3 {
		t.Fatal("未按组核对", err)
	}
	checkResumeSteps(t, steps)
}

// checkResumeSteps 刚收件不能算采用，漏掉的回执继续等待。
func checkResumeSteps(t *testing.T, steps []ImportStep) {
	t.Helper()
	if steps[0].Action != "ADOPT" || steps[0].State != "ACCEPTED" || steps[1].Action != "RESUME" || steps[2].Action != "VERIFY" {
		t.Fatal("断点恢复错误")
	}
}

// TestPER0058NoReplay 失权、已有受理和无查询能力均不允许重办。
func TestPER0058NoReplay(t *testing.T) {
	at := time.Unix(1800000000, 0)
	r := pausedImport(t, at)
	r.Check = func(_ []perstore.ImportRef) (map[string]bool, error) { return nil, nil }
	got, err := r.Recover(at)
	if err != nil || got[1].Action == "RESUME" || got[0].State != "ACCEPTED" {
		t.Fatal("未复核范围", err)
	}
	r.Groups[1].State = "ACCEPTED"
	r.Check = func(_ []perstore.ImportRef) (map[string]bool, error) { t.Fatal("原组已受理"); return nil, nil }
	got, err = r.Recover(at)
	if err != nil || got[1].Action != "VERIFY" {
		t.Fatal("旧状态与查证冲突", err)
	}
	// 缺少查证接口必须关闭续办。
	r.Lookup = nil
	if _, err = r.Recover(at); err == nil {
		t.Fatal("未查询即续办")
	}
}

// TestPER0058Completed 未过期禁止抢占，批次终态仍保留组内事实。
func TestPER0058Completed(t *testing.T) {
	at := time.Unix(1800000000, 0)
	r := pausedImport(t, at)
	r.Lookup = func(_ []perstore.ImportRef) (map[string]perstore.ImportReceipt, error) {
		t.Fatal("不应查询")
		return nil, nil
	}
	got, err := r.Recover(at.Add(-1))
	if err != nil || got[0].Action != "BUSY" {
		t.Fatal("抢占", err)
	}
	checkCompleted(t, r, at)
}

// checkCompleted 批次完成不表示每组都入职或已采用。
func checkCompleted(t *testing.T, r ImportRecovery, at time.Time) {
	t.Helper()
	r.Lease.State, r.Lease.Until = "COMPLETED", nil
	r.Groups[0].State, r.Groups[1].State, r.Groups[2].State = "ACCEPTED", "FAILED", "APPLIED"
	got, err := r.Recover(at)
	if err != nil || len(got) != 3 {
		t.Fatal("回读", err)
	}
	for i, s := range got {
		if s.Action != "READ" || s.State != r.Groups[i].State {
			t.Fatal("错误全员采用")
		}
	}
}

// TestPER0058Overlap 不同人组不得复用同一原文件行或同一 item。
func TestPER0058Overlap(t *testing.T) {
	at := time.Unix(1800000000, 0)
	for _, part := range []string{"行", "原件", "批次"} {
		r := pausedImport(t, at)
		a := &r.Groups[1].Attempt
		switch part {
		case "行":
			a.Unit.Lines[0].Row = 2
			a.Items = map[int]int64{2: 2}
		case "原件":
			a.Items[3] = 1
		case "批次":
			a.Ref.Batch++
		}
		// 在读取原命令前先拒绝不可信的组关系。
		if _, err := r.Recover(at.Add(-1)); err == nil {
			t.Errorf("%s 串组", part)
		}
	}
}
