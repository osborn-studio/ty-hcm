// 名单在办与入职全程互斥。结果未清不能退已采用组。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// concurrentEntry 即使其他公司发起入职也拦本组。
func concurrentEntry(stage string) per.Matter {
	return per.Matter{ID: 18, Tenant: 1, Subject: "p", Kind: "ENTRY", Stage: stage, Company: "other", Period: orgfacts.Period{From: "2026-03-01"}}
}

// TestPER0060EntryFirst 已发起、退回和撤回仍算在办。结果未明只查，其他人不受影响。
func TestPER0060EntryFirst(t *testing.T) {
	for stage, want := range map[string]string{"ISSUED": "RETURN", "PENDING": "RETURN", "RETURNED": "RETURN", "WITHDRAWN": "RETURN",
		"BLOCKED": "RETURN", "UNKNOWN": "QUERY", "CLOSED": "APPLY", "DRAFT": "APPLY"} {
		g := openingUnit()
		g.Matters = []per.Matter{concurrentEntry(stage)}
		if got := g.Decide("ACCEPTED", "PASS"); got.Action != want || got.Group != 5 || (want == "APPLY") != (len(got.Plan.Create) == 2) {
			t.Fatal("同人先发起", stage, got.Action)
		}
		// 只影响本人的全部行。
		g.Matters[0].Subject = "another"
		if got := g.Decide("ACCEPTED", "PASS"); got.Action != "APPLY" {
			t.Fatal("误挡其他人", got.Action)
		}
	}
}

// TestPER0060OpeningFirst 先送核挡其他公司入职。晚认退一人整组，启用成功则依现状办。
func TestPER0060OpeningFirst(t *testing.T) {
	g := openingUnit()
	guard, err := g.Reserve()
	if err != nil || len(guard) != 2 {
		t.Fatal("未覆盖全部公司", err)
	}
	entry := concurrentEntry("ISSUED")
	if _, err = per.CheckMatters(entry, guard); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("名单未拦发起", err)
	}
	checkOpeningLate(t, entry, guard)
}

// checkOpeningLate 后认同人时原组只退一次。
func checkOpeningLate(t *testing.T, entry per.Matter, guard []per.Matter) {
	t.Helper()
	for i := range guard {
		guard[i].LateMatch = true
	}
	_, ids, err := per.PlanMatterReturns(entry, guard)
	if err != nil || len(ids) != 1 || ids[0] != 5 {
		t.Fatal("退组不完整", ids, err)
	}
	// 落实后重新核对。
	for i := range guard {
		guard[i].Stage = "EFFECTIVE"
	}
	got, ids, err := per.PlanMatterReturns(entry, guard)
	if err != nil || !got.Recheck || len(ids) != 0 {
		t.Fatal("翻写已生效名单", err)
	}
}

// TestPER0060Matter 送核和采用均核原号、目标调入、资料改动及工作重叠。
func TestPER0060Matter(t *testing.T) {
	m, g := concurrentEntry("PENDING"), openingUnit()
	for _, kind := range []string{"TRANSFER", "RESTORE", "PROFILE", "MERGE", "EXIT_DATE", "WORK"} {
		b := m
		b.Kind, b.Company, b.Other = kind, "Y", "x"
		if kind == "TRANSFER" {
			b.Company, b.Target = "other", "Y"
		}
		if kind == "WORK" {
			b.Stage = "EFFECTIVE"
		}
		// 两处复核都不得放行。
		g.Matters = []per.Matter{b}
		guard, err := g.Reserve()
		if err == nil || len(guard) != 0 || g.Decide("ACCEPTED", "PASS").Action != "RETURN" {
			t.Fatal("未整组拦截", kind)
		}
	}
	checkOpeningWork(t, g)
}

// checkOpeningWork 在职只许用本工作原号补缺。
func checkOpeningWork(t *testing.T, g OpeningGroup) {
	t.Helper()
	openingExisting(&g)
	g.Matters[0].Company, g.Matters[0].ID = "J", 11
	if g.Decide("ACCEPTED", "PASS").Action != "APPLY" {
		t.Fatal("误拦原号补缺")
	}
}

// TestPER0060Decision 失权、撤回、未知、拒绝和已采用均不产生重复写入。
func TestPER0060Decision(t *testing.T) {
	g := openingUnit()
	for status, want := range map[string]string{"APPLIED": "READ", "UNKNOWN": "QUERY", "FAILED": "RETURN", "INVALID": "STOP"} {
		got := g.Decide(status, "PASS")
		if got.Action != want || len(got.Plan.Create) > 0 {
			t.Fatal("重复采用", status, got.Action)
		}
	}
	if g.Decide("ACCEPTED", "RETURN").Action != "RETURN" || g.Decide("ACCEPTED", "").Action != "STOP" {
		t.Fatal("无核对就采用")
	}
}

// TestPER0060Revoked 只失去核对者时先重派，原资料改变则退回。启用撤权后不能凭旧页签再核。
func TestPER0060Revoked(t *testing.T) {
	g := openingUnit()
	g.Review.Checker.Areas = nil
	if g.Decide("ACCEPTED", "PASS").Action != "REASSIGN" {
		t.Fatal("核对失权未重派")
	}
	g.Current.Facts = "new"
	if g.Decide("ACCEPTED", "PASS").Action != "RETURN" {
		t.Fatal("旧组引用新资料")
	}
	// 全部录完由配置人员收权。
	g = openingUnit()
	g.Review.Maker.Areas = nil
	if v, err := g.Reserve(); err == nil || v != nil || g.Decide("ACCEPTED", "PASS").Action != "RETURN" {
		t.Fatal("撤权后仍可提交或采用")
	}
}

// TestPER0060Reserve 遇到第二家未知结果时不能先因第一家冲突误退；送核同样须核共用值。
func TestPER0060Reserve(t *testing.T) {
	g := openingUnit()
	a, b := concurrentEntry("PENDING"), concurrentEntry("UNKNOWN")
	a.Kind, a.Company, b.Kind, b.Company = "EXIT", "J", "EXIT", "Y"
	g.Matters = []per.Matter{a, b}
	if g.Decide("ACCEPTED", "PASS").Action != "QUERY" {
		t.Fatal("其他行未核清就退组")
	}
	g.Matters = nil
	g.Rows[1].Profile.Card = "different"
	if rows, err := g.Reserve(); err == nil || len(rows) > 0 {
		t.Fatal("共用值不一致仍占在办")
	}
}

// TestPER0060LostSource 仅待核来源失效时重派，已采用只查，不回退有效工作。
func TestPER0060LostSource(t *testing.T) {
	g := openingUnit()
	g.Review.Checker = per.ActionAuthority{}
	g.Current.Checker = ""
	if g.Decide("ACCEPTED", "PASS").Action != "REASSIGN" {
		t.Fatal("单纯待核人失权导致退组")
	}
	if g.Decide("APPLIED", "PASS").Action != "READ" {
		t.Fatal("反向撤销已采用结果")
	}
	// 失权与原资料变化同时发生，原申请已失效。
	g.Current.Facts = "new"
	if g.Decide("ACCEPTED", "PASS").Action != "RETURN" {
		t.Fatal("新内容套用旧核对")
	}
}

// TestPER0060SecondWork 即使未发现异主，原号补缺也不能掩盖第二份冲突的在职工作。
func TestPER0060SecondWork(t *testing.T) {
	g := openingUnit()
	openingExisting(&g)
	m := concurrentEntry("EFFECTIVE")
	m.Kind, m.Company = "WORK", "J"
	g.Matters = []per.Matter{m}
	if g.Decide("ACCEPTED", "PASS").Action != "RETURN" {
		t.Fatal("误排除第二份工作")
	}
}
