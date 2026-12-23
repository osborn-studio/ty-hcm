//go:build perlive && linux

// 本文件生成独立实例联验使用的测试连接适配副本。
package server_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// perLabRunID 限定适配文件只服务于本轮独立实例。
const perLabRunID = "126275"

// perLabOverlaySpec 描述一个原测试文件中的唯一插入位置。
type perLabOverlaySpec struct {
	name   string // 原测试文件及输出副本的名称
	before string // 必须恰好命中一次的原始代码行
	after  string // 仅增加连接适配语句后的代码行
}

// perLabOverlayPlan 固定三处连接点，原测试及断言均原样保留。
var perLabOverlayPlan = []perLabOverlaySpec{
	{name: "http_test.go", before: "func startDB(t *testing.T) *localdb.Database {\n\tt.Helper()\n", after: "func startDB(t *testing.T) *localdb.Database {\n\tif os.Getenv(\"PER_LAB_RUN\") == \"126275\" {\n\t\treturn perLabDB(t)\n\t}\n\tt.Helper()\n"},
	{name: "books_test.go", before: "\treturn f\n", after: "\tperLabWire(t, f)\n\treturn f\n"},
	{name: "per_execution_processor_test.go", before: "func restartPersonnel(t *testing.T, f *fixture) {\n\tt.Helper()\n", after: "func restartPersonnel(t *testing.T, f *fixture) {\n\tif perLabExternal() {\n\t\tperLabRestart(t, f)\n\t\treturn\n\t}\n\tt.Helper()\n"},
}

// perLabOverlayFile 对应 go test -overlay 的 JSON 结构。
type perLabOverlayFile struct {
	Replace map[string]string `json:"Replace"` // 原测试与副本的绝对路径映射
}

// TestPERAcceptanceLabOverlay 在全新空目录生成三份连接适配副本。
func TestPERAcceptanceLabOverlay(t *testing.T) {
	// 运行标识不匹配时拒绝生成任何文件。
	if !perLabExternal() {
		t.Fatal("PER_LAB_RUN 必须为 126275")
	}
	root := perLabOverlayOutput(t)
	replacements := make(map[string]string, len(perLabOverlayPlan))
	// 每份副本只允许在指定位置出现一次精确替换。
	for _, spec := range perLabOverlayPlan {
		source, target := perLabOverlayCopy(t, root, spec)
		replacements[source] = target
	}
	perLabOverlayWriteJSON(t, root, replacements)
}

// perLabOverlayOutput 核对绝对输出路径并确保目录为空。
func perLabOverlayOutput(t *testing.T) string {
	t.Helper()
	root := os.Getenv("PER_LAB_OVERLAY")
	// 相对路径可能把测试副本误放入项目目录。
	if !filepath.IsAbs(root) {
		t.Fatal("PER_LAB_OVERLAY 必须为绝对路径")
	}
	perLabOverlayNewDir(t, root)
	return root
}

// perLabOverlayNewDir 创建不存在的目录，并拒绝任何已有内容。
func perLabOverlayNewDir(t *testing.T, root string) {
	t.Helper()
	info, err := os.Stat(root)
	// 目录尚不存在时创建本轮专用输出目录。
	if errors.Is(err, os.ErrNotExist) {
		ensure(t, os.MkdirAll(root, 0o700))
		info, err = os.Stat(root)
	}
	ensure(t, err)
	entries, err := os.ReadDir(root)
	ensure(t, err)
	// 已存在目录仅在为空时可用，避免覆盖并行任务文件。
	if !info.IsDir() || len(entries) != 0 {
		t.Fatal("PER_LAB_OVERLAY 必须指向全新空目录")
	}
}

// perLabOverlayCopy 精确插入一条连接逻辑并输出同名单文件副本。
func perLabOverlayCopy(t *testing.T, root string, spec perLabOverlaySpec) (string, string) {
	t.Helper()
	source, err := filepath.Abs(spec.name)
	ensure(t, err)
	data, err := os.ReadFile(source)
	ensure(t, err)
	original := string(data)
	// 原始代码行变化或命中数不唯一时立即受控失败。
	if strings.Count(original, spec.before) != 1 {
		t.Fatalf("%s 的连接插入点已变化或命中数不唯一", spec.name)
	}
	updated := strings.Replace(original, spec.before, spec.after, 1)
	target := filepath.Join(root, spec.name)
	ensure(t, os.WriteFile(target, []byte(updated), 0o600))
	return source, target
}

// perLabOverlayWriteJSON 写出仅供独立实例使用的绝对路径映射。
func perLabOverlayWriteJSON(t *testing.T, root string, replacements map[string]string) {
	t.Helper()
	data, err := json.MarshalIndent(perLabOverlayFile{Replace: replacements}, "", "  ")
	ensure(t, err)
	data = append(data, '\n')
	ensure(t, os.WriteFile(filepath.Join(root, "overlay.json"), data, 0o600))
}

// perLabExternal 只依据本轮环境标识决定是否接管原服务重建。
func perLabExternal() bool {
	return os.Getenv("PER_LAB_RUN") == perLabRunID
}
