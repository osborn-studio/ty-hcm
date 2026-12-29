// 与普通试走共用编译映射，按真实开关验证分组目录，无须启动试走数据库。
package server_test

import "testing"

// TestBrowserCatalogGroups 三组试走及人工环境均须有独立且唯一的离职权限。
func TestBrowserCatalogGroups(t *testing.T) {
	// 清除调用端继承的试走开关，各组单独启用自己的组合。
	for _, key := range []string{"PER_LIFECYCLE", "PER_EXIT", "PER_EXIT_DELAY", "PER_BRANCH_FIXTURE", "PER_MOVE_MATRIX", "PER_INTAKE_FIXTURE"} {
		t.Setenv(key, "")
	}
	for name, keys := range map[string][]string{
		"branch": {"PER_BRANCH_FIXTURE"},
		"matrix": {"PER_LIFECYCLE", "PER_MOVE_MATRIX"},
		"delay":  {"PER_LIFECYCLE", "PER_EXIT", "PER_EXIT_DELAY"},
		"manual": {"PER_LIFECYCLE", "PER_INTAKE_FIXTURE", "PER_EXIT"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, key := range keys {
				t.Setenv(key, "1")
			}
			checkBrowserCatalog(t, name)
		})
	}
}

// checkBrowserCatalog 分别检查离职动作以及各组特有的导入、晋升、退回资格。
func checkBrowserCatalog(t *testing.T, name string) {
	stores := []object{{"id": "a"}, {"id": "b"}}
	entry := object{"id": "per.entry", "action": "entry", "objects": stores, "profile": object{"fields": object{}}}
	counts := map[any]int{}
	for _, row := range browserCatalog(formalCatalog0037([]object{entry})) {
		counts[row["action"]]++
	}
	// 重复注册和漏注册均不能通过。
	special := map[string]string{"branch": "import", "matrix": "promote", "delay": "exit_return", "manual": "import"}
	for _, key := range []string{"exit", "exit_approve", "confirm_exit", special[name]} {
		if counts[key] != 1 {
			t.Errorf("%s 注册次数为 %d", key, counts[key])
		}
	}
}
