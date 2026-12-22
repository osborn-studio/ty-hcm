// Package legacycontract 用生成的 Protobuf 描述符验收旧入口 HcmPlatform 的切换合同。
// 本包只有测试：21 项操作的去向由人工逐项登记成基线，再与生成的描述符严格核对；不从运行中的服务反推，也不启动任何服务。
package legacycontract

import (
	"strings"
	"testing"
)

// TestPlatformOperationsMatchBaseline 断言生成的 HcmPlatform 描述符与 21 项操作基线严格双向相等，没有遗漏，也没有重复。
func TestPlatformOperationsMatchBaseline(t *testing.T) {
	got := platformOperations(t)
	// 原入口固定为 21 项操作，增删 RPC 都必须先改基线。
	if len(platformBaseline) != 21 {
		t.Errorf("操作基线应为 21 项，实际登记了 %d 项", len(platformBaseline))
	}
	if len(got) != 21 {
		t.Errorf("HcmPlatform 应暴露 21 项操作，生成的描述符实际为 %d 项", len(got))
	}
	// 按操作名、方法和路径的组合键，从基线到描述符、从描述符到基线各核对一遍。
	want, have := tally(platformBaseline), tally(got)
	problems := append(gaps(want, have, "基线", "描述符"), gaps(have, want, "描述符", "基线")...)
	// 每一处不一致单独报出：重复登记、描述符缺少、基线遗漏都能直接看到。
	for _, problem := range problems {
		t.Error(problem)
	}
}

// TestOperationsNamedOnce 断言基线和描述符里每个操作名都只出现一次，没有重复登记，也没有一条 RPC 挂多条 HTTP 绑定。
func TestOperationsNamedOnce(t *testing.T) {
	// 基线里同一个操作名出现两次，即登记重复。
	if dup := repeated(names(platformBaseline)); len(dup) > 0 {
		t.Errorf("基线重复登记操作名：%s", strings.Join(dup, "、"))
	}
	// 描述符里同一个操作名出现两次，说明这条 RPC 有多条 HTTP 绑定。
	if dup := repeated(names(platformOperations(t))); len(dup) > 0 {
		t.Errorf("描述符重复暴露操作名：%s", strings.Join(dup, "、"))
	}
}

// TestSessionNavigationRetained 断言 6 项会话导航操作保留在 HcmPlatform，没有迁往别的服务。
func TestSessionNavigationRetained(t *testing.T) {
	if len(sessionNavigation) != 6 {
		t.Fatalf("会话导航操作应为 6 项，实际列出 %d 项", len(sessionNavigation))
	}
	for _, name := range sessionNavigation {
		op, ok := named(platformBaseline, name)
		// 基线没有登记这一项，或登记了迁移和承接 RPC，都不算保留。
		if !ok || op.mode != retained || op.target != "" {
			t.Errorf("%s 应保留在 HcmPlatform，基线登记为 %+v", name, op)
		}
	}
}

// TestMyScopesStaysOnPlatform 断言 MyScopes 依 server 与 service 现状仍由 HcmPlatform 办理。
// 现状：internal/server/http.go 无条件注册 HcmPlatform，service 的 MyScopes 按当前选择回读本人范围，没有迁移。
func TestMyScopesStaysOnPlatform(t *testing.T) {
	op, ok := named(platformBaseline, myScopes)
	if !ok {
		t.Fatalf("基线没有登记 %s", myScopes)
	}
	// 登记为迁移或指向别的 RPC，都与 server 和 service 的现状不符。
	if op.mode != retained || op.target != "" {
		t.Errorf("%s 依现状应保留在 HcmPlatform，基线登记为 %+v", myScopes, op)
	}
}

// TestManagementActionsHaveTakeover 断言 14 项管理动作逐项登记了去向：
// 承接方式只能是保留、迁移或部分迁移；迁移和部分迁移必须指向 HcmPlatform 以外的承接 RPC，部分迁移还要写明已停办的动作。
func TestManagementActionsHaveTakeover(t *testing.T) {
	actions := managementActions(platformBaseline)
	if len(actions) != 14 {
		t.Fatalf("管理动作应为 14 项，实际 %d 项", len(actions))
	}
	// 逐项核对去向登记是否自洽。
	for _, op := range actions {
		for _, problem := range takeoverProblems(op) {
			t.Errorf("%s %s", op.name, problem)
		}
	}
}

// TestTakeoverTargetsExist 断言基线引用的每个承接 RPC 都登记了方法和路径，并且在生成的目标服务描述符里确实存在。
func TestTakeoverTargetsExist(t *testing.T) {
	used := map[string]bool{}
	for _, op := range platformBaseline {
		// 没有承接 RPC 的操作无需核对。
		if op.target == "" {
			continue
		}
		used[op.target] = true
		checkTarget(t, op.target)
	}
	// 登记过的承接 RPC 必须被某项旧操作用到，不留下无人引用的目标。
	for target := range successors {
		// 无人引用的登记会掩盖已经失效的映射。
		if !used[target] {
			t.Errorf("承接 RPC %s 没有被任何旧操作引用", target)
		}
	}
}
