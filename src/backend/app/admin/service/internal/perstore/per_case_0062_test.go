// 工作备注校验只使用合成输入，不写人员或材料表。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0062Restricted 旧入口也不能将受限值或部分掩码写入备注。
func TestPER0062Restricted(t *testing.T) {
	for i, value := range []string{"请找*同事", "交＊接", "  ", "\u200b", "银行卡 0000 1111 2222 3333", "证件 A1234567", "110000199901010000", "136-0000-0000", "基本工资 5200", "￥５０.００", "月薪伍仟元", "5000.00", "卡号：ABCD"} {
		n := perRosterNote()
		n.Patch = per.NotePatch{Value: &value}
		got, changed, err := n.Next(perRosterRow())
		if !errors.Is(err, roles.ErrInvalid) || changed || got != "" {
			t.Errorf("可写受限正文 %d", i)
		}
	}
	// 常规工作安排不属于工资金额。
	n := perRosterNote()
	value := "周三 10:30 完成交接"
	n.Patch.Value = &value
	perRosterCheck(t, n, perRosterRow(), perRosterWant{value: value, changed: true})
}

// noteState 锁内工作状态和版本均来自服务器，不能由客户端自报。
func noteState() (WorkNoteState, WorkNoteChange) {
	v := "已交接"
	version := int64(3)
	state := WorkNoteState{Employment: 12, Edition: 3, Today: "2026-12-26", Day: "2026-12-26", Active: true, Writable: true}
	patch := WorkNoteChange{Employment: 12, Previous: &version, Mask: "note", Patch: per.NotePatch{Value: &v}}
	return state, patch
}

// TestPER0062WorkNote 独立更新、确认清空和首次新增只准备下一版。
func TestPER0062WorkNote(t *testing.T) {
	s, q := noteState()
	got, err := q.Next(s)
	if err != nil || got.Edition != 4 || got.Employment != 12 || got.Value != "已交接" || got.Cleared || s.Edition != 3 {
		t.Fatal("未追加", err)
	}
	q.Patch = per.NotePatch{Clear: true, Confirm: true}
	got, err = q.Next(s)
	if err != nil || !got.Cleared || got.Value != "" || got.Edition != 4 {
		t.Fatal("未明确清空", err)
	}
	// 原来没有一版时仅允许显式创建。
	s, q = noteState()
	s.Edition, q.Previous = 0, nil
	got, err = q.Next(s)
	if err != nil || got.Edition != 1 {
		t.Fatal("首次写", err)
	}
}

// TestPER0062WorkNoteScope 不得以人版本、他司工作、历史页或只读授权替代前版。
func TestPER0062WorkNoteScope(t *testing.T) {
	for i, change := range []func(*WorkNoteState){
		func(s *WorkNoteState) { s.Employment++ },
		func(s *WorkNoteState) { s.Edition++ },
		func(s *WorkNoteState) { s.Active = false },
		func(s *WorkNoteState) { s.Historical = true },
		func(s *WorkNoteState) { s.Day = "2026-12-25" },
		func(s *WorkNoteState) { s.Today = "" },
		func(s *WorkNoteState) { s.Writable = false },
	} {
		// 失败不留下正文或未受理版本。
		s, q := noteState()
		change(&s)
		if got, e := q.Next(s); e == nil || got != (WorkNoteVersion{}) {
			t.Errorf("失效依据 %d", i)
		}
	}
}

// TestPER0062WorkNoteMask 不许混写其他字段或用空文本清空。
func TestPER0062WorkNoteMask(t *testing.T) {
	for i, change := range []func(*WorkNoteChange){
		func(q *WorkNoteChange) { q.Mask = "note,salary" },
		func(q *WorkNoteChange) { q.Mask = "" },
		func(q *WorkNoteChange) { q.Previous = nil },
		func(q *WorkNoteChange) { q.Patch = per.NotePatch{Clear: true} },
		func(q *WorkNoteChange) { q.Patch = per.NotePatch{} },
		func(q *WorkNoteChange) { q.Patch.Confirm = true },
		func(q *WorkNoteChange) { *q.Patch.Value = "  " },
		func(q *WorkNoteChange) { *q.Patch.Value = "月薪 8000" },
	} {
		// 各请求从同一正确版本开始。
		s, q := noteState()
		change(&q)
		if got, e := q.Next(s); e == nil || got != (WorkNoteVersion{}) {
			t.Errorf("掩码或正文 %d", i)
		}
	}
}

// TestPER0062NoteAt 列表与详情只取当日该工作的最后一版，已清空不得回退。
func TestPER0062NoteAt(t *testing.T) {
	vs := []WorkNoteVersion{
		{Employment: 12, Edition: 2, On: "2026-12-05", Cleared: true},
		{Employment: 13, Edition: 9, On: "2026-12-01", Value: "他司"},
		{Employment: 12, Edition: 1, On: "2026-12-01", Value: "原备注"},
		{Employment: 12, Edition: 4, On: "2026-12-08", Value: "旧字段", Legacy: true},
	}
	for day, want := range map[string]int64{"2026-11-30": 0, "2026-12-04": 1, "2026-12-05": 2, "2026-12-10": 2} {
		got, e := NoteAt(vs, 12, day)
		if e != nil || got.Edition != want || want == 2 && got.Value != "" {
			t.Fatal("历史泄露", day, e)
		}
	}
	// 补齐可证归属和时间才准采用旧字段。
	vs[3].Proven = true
	got, e := NoteAt(vs, 12, "2026-12-10")
	if e != nil || got.Value != "旧字段" {
		t.Fatal("旧映射", e)
	}
}

// TestPER0062NoteDate 不把明确的工作日期当作连续证卡号码，也不能删掉日期两侧的受限值。
func TestPER0062NoteDate(t *testing.T) {
	s, q := noteState()
	value := "2026-12-30 完成交接"
	q.Patch.Value = &value
	if got, e := q.Next(s); e != nil || got.Value != value {
		t.Fatal("普通交接日期被拒", e)
	}
	value = "2026-12-30 交接 0000 1111 2222"
	if _, e := q.Next(s); e == nil {
		t.Fatal("日期掩盖卡号")
	}
}

// TestPER0062NoteContext 工作资料及班次编号未出现受限值时允许记录。
func TestPER0062NoteContext(t *testing.T) {
	s, q := noteState()
	value := "第2班资料已交接"
	q.Patch.Value = &value
	if v, e := q.Next(s); e != nil || v.Value != value {
		t.Fatal("资料说明被误拒", e)
	}
}

// TestPER0062SensitiveSeparators 收款号中的分隔符、薪资简写和中文金额都不能绕过筛查。
func TestPER0062SensitiveSeparators(t *testing.T) {
	s, q := noteState()
	for i, value := range []string{"留存 0000.1111.2222.3333", "每月 5000/月", "调资 5200", "月薪五〇〇〇", "收款 1234，5678，9012，3456", "证件 AB12CD34", "计酬一百二十三"} {
		q.Patch.Value = &value
		if got, e := q.Next(s); !errors.Is(e, roles.ErrInvalid) || got.Value != "" {
			t.Errorf("受限正文绕过 %d", i)
		}
	}
}
