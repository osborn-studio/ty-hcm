// 验证新人确认只在核查通过后调用逐人事务，失联后只能按原登记查命令。
package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// confirmHires 只传预检摘要与明确选中的人组。
func confirmHires(t *testing.T, p HirePreview, f *fakeHires, keys ...string) []HireResult {
	t.Helper()
	got, e := p.Confirm(context.Background(), p.plan.Basis.First, directory.ImportSelection{Snapshot: p.Snapshot(), Keys: keys}, f)
	if e != nil {
		t.Error(e)
	}
	return got
}

// TestPER0059Issue 不足只提示，已有账号复用，无账号逐人开通，同一登记重传按原组读。
func TestPER0059Issue(t *testing.T) {
	book := hireSheet(t)
	book[0].Rows[1][2] = "已核账号"
	p := previewHires(t, book, matchLogin)
	f := &fakeHires{}
	got := confirmHires(t, p, f)
	if len(got) != 2 || got[0].State != "FILL" || got[1].State != "FILL" || got[0].Case == got[1].Case || f.opens != 1 || f.issues != 2 {
		t.Fatal("开户或本人单异常")
	}
	// 交换顺序后以预检到确认期间已有其他批提交的场景回查。
	book[0].Rows[1], book[0].Rows[2] = book[0].Rows[2], book[0].Rows[1]
	next := confirmHires(t, previewHires(t, book, matchLogin), f)
	if len(next) != 2 || next[0].Case != got[0].Case || next[1].Case != got[1].Case || f.opens != 1 || f.issues != 2 {
		t.Fatal("换序重复办理")
	}
}

// TestPER0059Lost 已经提交后失联，原号同内容回读，改内容只查原单。
func TestPER0059Lost(t *testing.T) {
	book := hireSheet(t)
	p := previewHires(t, book, checkedHires)
	key := p.Notices()[0].Key
	f := &fakeHires{lose: true}
	first := confirmHires(t, p, f, key)
	if len(first) != 1 || first[0].State != "VERIFY" || first[0].Case != 0 {
		t.Fatal("失联伪造确定结果")
	}
	retry := confirmHires(t, p, f, key)
	if retry[0].Case <= 0 || retry[0].State != "ACCEPTED" {
		t.Fatal("未按原命令查回")
	}
	// 同登记修改用工安排仍指回原人，不按新内容再发。
	book[0].Rows[1][8] = "2300"
	changed := confirmHires(t, previewHires(t, book, checkedHires), f, key)
	if changed[0].State != "ORIGINAL" || changed[0].Case != 0 || f.issues != 1 || f.opens != 1 {
		t.Fatal("重复开户或改写原单")
	}
}

// TestPER0059Concurrent 两个并发确认只提交一次，同一人均读到同一真实原单。
func TestPER0059Concurrent(t *testing.T) {
	p, f := previewHires(t, hireSheet(t), checkedHires), &fakeHires{}
	var wg sync.WaitGroup
	out := make(chan int64, 2)
	for range 2 {
		wg.Go(func() {
			got := confirmHires(t, p, f, p.Notices()[0].Key)
			out <- singleCase(got)
		})
	}
	// 等两人均拿到回执再核对。
	wg.Wait()
	a, b := <-out, <-out
	if a <= 0 || a != b || f.opens != 1 || f.issues != 1 {
		t.Fatal("同登记双开")
	}
}

// TestPER0059Rollback 单人交易未提交不能发布回执；再次确认仍须核对原依据。
func TestPER0059Rollback(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	for _, f := range []*fakeHires{{bad: true}, {fail: true}, {tweak: func(l *HireLock) { l.Receipt.State = "UNKNOWN" }},
		{tweak: func(l *HireLock) { l.Allowed = false }}, {tweak: func(l *HireLock) { l.Match.Subject = "另一人" }},
		{tweak: func(l *HireLock) { l.Person.Book++ }}, {tweak: func(l *HireLock) { l.Legacy = true }},
		{tweak: func(l *HireLock) { l.At = l.At.Add(24 * time.Hour) }}, {tweak: func(l *HireLock) { l.Receipt.Case = 79 }},
	} {
		got := confirmHires(t, p, f)
		if len(got) != 2 || got[0].Case != 0 || got[1].Case != 0 || f.opens != 0 || f.issues != 0 {
			t.Error("错误发布或双写")
		}
	}
}

// TestPER0059Choose 未过预检默认不能确认，明选仅办理独立合格组；原来源模板不能重开。
func TestPER0059Choose(t *testing.T) {
	book := hireSheet(t)
	book[0].Rows[1][8] = "0"
	p := previewHires(t, book, checkedHires)
	f := &fakeHires{}
	sel := directory.ImportSelection{Snapshot: p.Snapshot()}
	if _, e := p.Confirm(context.Background(), p.plan.Basis.First, sel, f); e == nil || f.issues != 0 {
		t.Fatal("带错默认提交")
	}
	// 明选独立组仅办理该人。
	got := confirmHires(t, p, f, p.Notices()[1].Key)
	if len(got) != 1 || got[0].State != "FILL" || f.issues != 1 {
		t.Fatal("独立合格组未发单")
	}
	checkOldHire(t, p, sel, f)
}

// checkOldHire 旧批次只允许原读入口查回执。
func checkOldHire(t *testing.T, p HirePreview, sel directory.ImportSelection, f *fakeHires) {
	t.Helper()
	for _, layout := range []perfile.ImportLayout{perfile.Version, perfile.OpeningLayout} {
		p.plan.Basis.Layout = layout
		if _, e := p.Confirm(context.Background(), p.plan.Basis.First, sel, f); e == nil || f.issues != 1 {
			t.Fatal("旧模板可发新单")
		}
	}
}

// matchLogin 模拟已绑定的唯一账号。
func matchLogin(x HireIndex) {
	checkedHires(x)
	for i, h := range x.Matches {
		if h.Login != "" {
			h.Account = 22
			x.Matches[i] = h
		}
	}
}

// singleCase 数量错误与空回执一样均需拒绝。
func singleCase(got []HireResult) int64 {
	if len(got) != 1 {
		return 0
	}
	return got[0].Case
}

// TestPER0059Isolate 单人失权不影响另一人，旧来源仅允许回查真实回执。
func TestPER0059Isolate(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	f := &fakeHires{denied: p.plan.Groups[0].Unit.Lines[0].Row}
	got := confirmHires(t, p, f)
	if len(got) != 2 || got[0].State != "FAILED" || got[0].Case != 0 || got[1].Case <= 0 || f.issues != 1 {
		t.Fatal("失权影响范围错误")
	}
	// 旧来源即使重新获权，也不能发起新单。
	f.denied = 0
	f.tweak = func(l *HireLock) { l.Legacy = true }
	retry := confirmHires(t, p, f)
	if len(retry) != 2 || retry[0].Case != 0 || retry[1].State != "ACCEPTED" || retry[1].Case != got[1].Case || f.issues != 1 {
		t.Fatal("旧来源未按原回执只读")
	}
}

// TestPER0059Origin 一致的伪造指向也不能替换登记业务键。
func TestPER0059Origin(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	f := &fakeHires{}
	a, b := p.Notices()[0], p.Notices()[1]
	if singleCase(confirmHires(t, p, f, a.Key)) <= 0 {
		t.Fatal("缺初始回执")
	}
	// 当前组和回执引用的行一起串号，组摘要和命令号不变。
	f.tweak = func(l *HireLock) {
		l.Attempt.Unit.Lines[0].Origin = b.Key
		l.Receipt.Lines[0].Route.Origin = b.Key
	}
	got := confirmHires(t, p, f, a.Key)
	if len(got) != 1 || got[0].Case != 0 || got[0].State != "VERIFY" || f.issues != 1 {
		t.Fatal("登记和行不对应仍回传原单")
	}
}

// TestPER0059Definite 进锁后明确拒绝的组未办理，原命令未知和提交失联仍只可核实。
func TestPER0059Definite(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	key := p.Notices()[0].Key
	for _, deny := range []func(*HireLock){
		func(l *HireLock) { l.Allowed = false }, func(l *HireLock) { l.Legacy = true },
		func(l *HireLock) { l.At = l.At.Add(24 * time.Hour) }, func(l *HireLock) { l.Match.Subject = "失效" },
		func(l *HireLock) { l.Person.Book++ },
	} {
		f := &fakeHires{tweak: deny}
		got := confirmHires(t, p, f, key)
		if len(got) != 1 || got[0].State != "FAILED" || got[0].Case != 0 || f.issues != 0 {
			t.Error("确定未办理被混为结果不明", got)
		}
	}
	// 每次仅改变一项锁内条件，避免其他拒绝原因掩盖结果。
	f := &fakeHires{tweak: func(l *HireLock) { l.Receipt.State = "UNKNOWN" }}
	got := confirmHires(t, p, f, key)
	if len(got) != 1 || got[0].State != "VERIFY" || got[0].Case != 0 || f.issues != 0 {
		t.Fatal("不明结果不能当成拒绝", got)
	}
}
