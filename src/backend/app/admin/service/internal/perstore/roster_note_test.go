// 名册备注仅以合成人员行验证纯判定，拒绝路径不得触达数据库。
package perstore

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// perRosterWant 是一次备注判定的完整期望，失败时结果必须全部清零。
type perRosterWant struct {
	value   string // 期望备注值
	changed bool   // 期望是否变更
	err     error  // 期望业务错误
}

// perRosterReject 描述一个请求或人员行拒绝场景。
type perRosterReject struct {
	name   string                               // 场景名称
	change func(*RosterNote, *ent.HcmPerPerson) // 对合法基准的单项改动
	want   error                                // 期望业务错误
}

// perRosterRow 构造企业 1 中版本 3 的 ACTIVE 人员行。
func perRosterRow() *ent.HcmPerPerson {
	note := "原备注"
	return &ent.HcmPerPerson{ID: 9, TenantID: 1, Version: 3, State: "ACTIVE", Note: &note}
}

// perRosterNote 构造一次具备写权且显式修改 note 的合法请求。
func perRosterNote() RosterNote {
	value := "新备注"
	return RosterNote{
		Tenant: 1, PersonID: 9, Version: 3, Mask: "note", Writable: true,
		Patch: per.NotePatch{Value: &value}, Now: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
	}
}

// perRosterCheck 核对 Next 的值、变更标记和错误，失败不得泄露原值。
func perRosterCheck(t *testing.T, n RosterNote, row *ent.HcmPerPerson, want perRosterWant) {
	t.Helper()
	value, changed, err := n.Next(row)
	// 三个返回值和错误必须作为同一判定结果核对。
	if !errors.Is(err, want.err) || value != want.value || changed != want.changed {
		t.Fatalf("Next 得 (%q, %v, %v)，望 (%q, %v, %v)", value, changed, err, want.value, want.changed, want.err)
	}
}

// TestPERRosterNoteNextChanges 验证写值、同值和显式清空共用 NotePatch 校验。
func TestPERRosterNoteNextChanges(t *testing.T) {
	same, other := "原备注", "另一备注"
	tests := []struct {
		name    string        // 场景名称
		patch   per.NotePatch // 备注补丁
		value   string        // 期望备注
		changed bool          // 期望变更标记
	}{
		{"写入新值", per.NotePatch{Value: &other}, "另一备注", true},
		{"同值不变更", per.NotePatch{Value: &same}, "原备注", false},
		{"确认后清空", per.NotePatch{Clear: true, Confirm: true}, "", true},
	}
	// 每个成功场景都从同一合成人员行开始。
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n := perRosterNote()
			n.Patch = tc.patch
			perRosterCheck(t, n, perRosterRow(), perRosterWant{value: tc.value, changed: tc.changed})
		})
	}
}

// TestPERRosterNoteNextNoop 验证空掩码和全空补丁保留原值，空备注也保持不变。
func TestPERRosterNoteNextNoop(t *testing.T) {
	n := perRosterNote()
	n.Mask, n.Patch = "", per.NotePatch{}
	perRosterCheck(t, n, perRosterRow(), perRosterWant{value: "原备注"})
	// 原字段为 NULL 时，无操作仍返回空字符串且不产生版本变更。
	row := perRosterRow()
	row.Note = nil
	perRosterCheck(t, n, row, perRosterWant{})
	// 已确认清空的空字段同样不是一次变更。
	n = perRosterNote()
	n.Patch = per.NotePatch{Clear: true, Confirm: true}
	perRosterCheck(t, n, row, perRosterWant{})
}

// TestPERRosterNoteNextMaskRejected 验证掩码只接受精确的 note，且必须携带显式修改。
func TestPERRosterNoteNextMaskRejected(t *testing.T) {
	for _, mask := range []string{"", "NOTE", "Note", "note ", " note", "note,displayName", "displayName", "*"} {
		n := perRosterNote()
		n.Mask = mask
		t.Run(mask, func(t *testing.T) { perRosterCheck(t, n, perRosterRow(), perRosterWant{err: roles.ErrInvalid}) })
	}
	// note 掩码不能由全空补丁或仅确认标记冒充显式修改。
	for _, patch := range []per.NotePatch{{}, {Confirm: true}} {
		n := perRosterNote()
		n.Patch = patch
		perRosterCheck(t, n, perRosterRow(), perRosterWant{err: roles.ErrInvalid})
	}
}

// perRosterPatchCase 描述一类补丁或写权拒绝场景。
type perRosterPatchCase struct {
	name     string        // 场景名称
	patch    per.NotePatch // 非法或越权补丁
	writable bool          // 字段写权
	want     error         // 期望业务错误
}

// perRosterPatchCases 提供互相独立的写权、文本和清空反例。
func perRosterPatchCases(invalid, masked string) []perRosterPatchCase {
	return []perRosterPatchCase{
		{"无写权写值", perRosterNote().Patch, false, roles.ErrForbidden},
		{"无写权清空", per.NotePatch{Clear: true, Confirm: true}, false, roles.ErrForbidden},
		{"清空未确认", per.NotePatch{Clear: true}, true, roles.ErrInvalid},
		{"清空同时传值", per.NotePatch{Value: &invalid, Clear: true, Confirm: true}, true, roles.ErrInvalid},
		{"文本首尾空白", per.NotePatch{Value: &invalid}, true, roles.ErrInvalid},
		{"脱敏值写回", per.NotePatch{Value: &masked}, true, roles.ErrInvalid},
	}
}

// TestPERRosterNoteNextPatchRejected 验证写权和 Apply 的文本、清空规则均映射为 roles 错误。
func TestPERRosterNoteNextPatchRejected(t *testing.T) {
	// 所有拒绝都必须返回零值和 false。
	for _, tc := range perRosterPatchCases(" 新备注", "张***") {
		n := perRosterNote()
		n.Patch, n.Writable = tc.patch, tc.writable
		t.Run(tc.name, func(t *testing.T) { perRosterCheck(t, n, perRosterRow(), perRosterWant{err: tc.want}) })
	}
}

// perRosterSubjectCases 提供主体、状态、版本和存储边界的独立反例。
func perRosterSubjectCases() []perRosterReject {
	return []perRosterReject{
		{"请求企业无效", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Tenant = 0 }, roles.ErrInvalid},
		{"请求人员无效", func(n *RosterNote, _ *ent.HcmPerPerson) { n.PersonID = 0 }, roles.ErrInvalid},
		{"请求版本无效", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Version = 0 }, roles.ErrInvalid},
		{"版本溢出", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Version = math.MaxInt64 }, roles.ErrInvalid},
		// 请求有效也必须与实际人员一致。
		{"企业冲突", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Tenant = 2 }, roles.ErrConflict},
		{"人员冲突", func(n *RosterNote, _ *ent.HcmPerPerson) { n.PersonID = 10 }, roles.ErrConflict},
		{"旧版本", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Version = 2 }, roles.ErrConflict},
		{"非 ACTIVE", func(_ *RosterNote, r *ent.HcmPerPerson) { r.State = "MERGED" }, roles.ErrConflict},
		{"人员行无效", func(_ *RosterNote, r *ent.HcmPerPerson) { r.ID = 0 }, roles.ErrInvalid},
		{"服务时刻无效", func(n *RosterNote, _ *ent.HcmPerPerson) { n.Now = time.Time{} }, roles.ErrInvalid},
	}
}

// TestPERRosterNoteNextSubjectRejected 验证主体、状态、版本及存储边界。
func TestPERRosterNoteNextSubjectRejected(t *testing.T) {
	perRosterCheck(t, perRosterNote(), nil, perRosterWant{err: roles.ErrInvalid})
	// 逐项单独修改合法基准，避免错误优先级掩盖场景。
	for _, tc := range perRosterSubjectCases() {
		n, row := perRosterNote(), perRosterRow()
		tc.change(&n, row)
		t.Run(tc.name, func(t *testing.T) { perRosterCheck(t, n, row, perRosterWant{err: tc.want}) })
	}
}

// TestPERRosterNoteSavePureReject 验证 Save 复用拒绝判定，并在实际变更前要求调用方事务。
func TestPERRosterNoteSavePureReject(t *testing.T) {
	row := perRosterRow()
	saved, err := perRosterNote().Save(context.Background(), nil, row)
	// 合法变更缺少事务时按非法输入拒绝，不返回人员行。
	if !errors.Is(err, roles.ErrInvalid) || saved != nil {
		t.Fatalf("缺事务得 (%v, %v)，望 (nil, %v)", saved, err, roles.ErrInvalid)
	}
	// 主体冲突必须在检查事务之前拒绝。
	n := perRosterNote()
	n.Version = 2
	saved, err = n.Save(context.Background(), nil, row)
	if !errors.Is(err, roles.ErrConflict) || saved != nil {
		t.Fatalf("版本冲突得 (%v, %v)，望 (nil, %v)", saved, err, roles.ErrConflict)
	}
}

// TestPERRosterFieldModes 验证原文、Unicode 首字脱敏和未知模式的空结果。
func TestPERRosterFieldModes(t *testing.T) {
	tests := []struct {
		value string // 原始字段值
		mode  string // 展示模式
		want  string // 期望输出
	}{
		{"张三", "read", "张三"}, {"张三", "masked", "张***"}, {"张", "masked", "***"},
		{"Alice", "read", "Alice"}, {"Alice", "masked", "A***"}, {"🙂", "masked", "***"},
		{"🙂甲", "masked", "🙂***"}, {"", "read", ""}, {"", "masked", ""},
		{"张三", "READ", ""}, {"张三", "", ""}, {"张三", "other", ""},
	}
	// 所有分支均为纯字符串判定。
	for _, tc := range tests {
		if got := RosterField(tc.value, tc.mode); got != tc.want {
			t.Errorf("RosterField(%q, %q)=%q，望 %q", tc.value, tc.mode, got, tc.want)
		}
	}
}
