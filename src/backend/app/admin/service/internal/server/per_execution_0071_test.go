// 0071 本轮执行记录必须同时包含具体测试和所属包的成功退出。
package server_test

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071Execution 拒绝同名异包、前缀、仅子项、跳过、失败、残缺或多次结果。
func TestPER0071Execution(t *testing.T) {
	const pkg = "go-wind-admin/app/admin/service/internal/server"
	const name = "TestPERExample"
	for _, end := range []string{"pass", "fail", "skip", "run"} {
		list := executionList71(t, pkg, name, end)
		require.Equal(t, end == "pass", list.passed(pkg, name))
		require.False(t, list.passed(pkg+"2", name))
		require.False(t, list.passed(pkg, name[:8]))
	}
	require.False(t, executionList71(t, pkg, name+"/子项", "pass").passed(pkg, name))
	// 重放同一测试的两次矛盾结论不能互相覆盖。
	list := make(execution71)
	list.record(pkg, name, "run")
	list.record(pkg, name, "fail")
	list.record(pkg, name, "run")
	list.record(pkg, name, "pass")
	list.record(pkg, "", "pass")
	require.False(t, list.passed(pkg, name))
}

// executionList71 使用与 go test -json 相同的事件序列，包未收尾前不计通过。
func executionList71(t *testing.T, pkg, name, end string) execution71 {
	list := make(execution71)
	list.record(pkg, name, "run")
	list.record(pkg, name, end)
	require.False(t, list.passed(pkg, name))
	list.record(pkg, "", "pass")
	return list
}

// TestPER0071BrokenList 畸形记录和子测跳过不能因顶层通过而代签。
func TestPER0071BrokenList(t *testing.T) {
	list := make(execution71)
	require.Error(t, list.decode(strings.NewReader("{")))
	list.record("p", "TestA", "run")
	list.record("p", "TestA/缺件", "skip")
	list.record("p", "TestA", "pass")
	list.record("p", "", "pass")
	require.False(t, list.passed("p", "TestA"))
}

// execution71 按完整包路径与测试名记录本轮终态，忽略输出内容。
type execution71 map[[2]string]string

// record 跳过任一子项即视为整项证据不全，禁止后到的父项通过覆盖它。
func (list execution71) record(pkg, name, action string) {
	if name == "" {
		list.packageResult(pkg, action)
		return
	}
	top, _, sub := strings.Cut(name, "/")
	key := [2]string{pkg, top}
	if sub && action != "skip" && action != "fail" {
		return
	}
	list.testResult(key, action)
}

// testResult 同一轮每个顶层用例只能执行一次。
func (list execution71) testResult(key [2]string, action string) {
	switch action {
	case "run":
		if list[key] == "" {
			list[key] = "run"
			return
		}
	// 孤立的通过事件不能代替完整运行。
	case "pass":
		if list[key] == "run" {
			list[key] = "pass"
			return
		}
	case "fail", "skip":
	default:
		return
	}
	list[key] = "invalid"
}

// packageResult 每批单独收尾，缺失包结果的测试不得借下一批的通过记录。
func (list execution71) packageResult(pkg, action string) {
	if action != "pass" && action != "fail" && action != "skip" && action != "start" {
		return
	}
	for key, state := range list {
		if key[0] != pkg || state != "pass" && state != "run" {
			continue
		}
		list[key] = "invalid"
		if action == "pass" && state == "pass" {
			list[key] = "complete"
		}
	}
}

// passed 包失败、清单截断、缺少顶层运行事件均无效。
func (list execution71) passed(pkg, name string) bool {
	return list[[2]string{pkg, name}] == "complete"
}

// decode 顺序处理本轮逐包 go test -json 的原始事件，不依赖文本日志或文件摘要。
func (list execution71) decode(r io.Reader) error {
	d := json.NewDecoder(r)
	for {
		var e struct {
			Package string // 模块全路径
			Test    string // 测试名，可含子项
			Action  string // 执行事件
		}
		// 仅完整读取到文件结束才采纳记录。
		if err := d.Decode(&e); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		list.record(e.Package, e.Test, e.Action)
	}
}

// currentExecution71 仅在未指定清单时返回 nil，空文件仍须逐项核对执行结果。
func currentExecution71(t *testing.T) execution71 {
	name := os.Getenv("PER0071_RESULTS")
	if name == "" {
		return nil
	}
	list := make(execution71)
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { require.NoError(t, f.Close()) }()
	if err = list.decode(f); err != nil {
		t.Fatal(err)
	}
	return list
}

// TestPER0071ResultsMode 只有未指定清单时可以单独核对登记。
func TestPER0071ResultsMode(t *testing.T) {
	t.Setenv("PER0071_RESULTS", "")
	require.Nil(t, currentExecution71(t))
	f, err := os.CreateTemp(t.TempDir(), "results")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	t.Setenv("PER0071_RESULTS", f.Name())
	list := currentExecution71(t)
	require.NotNil(t, list)
	require.False(t, list.passed("p", "TestA"))
}

// TestPER0071Batches 同包分次执行可以合并，尾批缺结论不能借用前一批包结果。
func TestPER0071Batches(t *testing.T) {
	list := executionList71(t, "p", "TestA", "pass")
	list.record("p", "", "start")
	list.record("p", "TestB", "run")
	list.record("p", "TestB", "pass")
	require.False(t, list.passed("p", "TestB"))
	list.record("p", "", "pass")
	require.True(t, list.passed("p", "TestA"))
	require.True(t, list.passed("p", "TestB"))
	list.record("p", "", "start")
	list.record("p", "TestC", "run")
	list.record("p", "TestC", "pass")
	list.record("p", "", "fail")
	require.False(t, list.passed("p", "TestC"))
}
