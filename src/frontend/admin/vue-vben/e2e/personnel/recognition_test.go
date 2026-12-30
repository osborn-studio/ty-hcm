// 0009 仅在独立联验中启用本机识别，单据、照片、任务和提示均走正式逻辑。
package server_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// 每张合成原单由不同专号填报，避免已核验的版本影响下一组。
func recognitionStages(t *testing.T, x *formal0037) {
	if !x.platform.RecognitionConfig().Enabled {
		t.Fatal("本机识别进程未启动")
	}
	for i, suffix := range []string{"甲", "乙", "丙", "丁", "戊", "己", "庚", "辛"} {
		e := browserIssue(t, x, "林样"+suffix, 60+i)
		path := filepath.Join(os.TempDir(), "ocr-user-"+strconv.Itoa(i))
		ensure(t, os.WriteFile(path, []byte(e.login), 0600))
	}
}

// 启动时固定本机引擎，模拟运行中停机时保留同一工作器。
func recognitionRounds(t *testing.T, x *formal0037, root string) func() {
	if os.Getenv("PER_OCR_E2E") != "1" {
		return func() {}
	}
	cfg := x.platform.RecognitionConfig()
	worker := service.NewRecognitionWorker(x.db.Client, x.platform.Materials, cfg, time.Minute)
	return func() { recognitionCommand(t, worker, root) }
}

// 仅在本人归单后触发正式后台的一轮扫描，触发文件不包含业务内容。
func recognitionCommand(t *testing.T, worker *service.RecognitionWorker, root string) {
	trigger := filepath.Join(root, "recognize")
	if _, err := os.Stat(trigger); err != nil {
		return
	}
	// 与服务启动时的单轮预算一致，超时任务留给下一轮。
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	n, err := worker.Round(viewer.NewSystemViewerContext(ctx), time.Now().UTC())
	ensure(t, err)
	ensure(t, os.Remove(trigger))
	ensure(t, os.WriteFile(filepath.Join(root, "recognized"), []byte(strconv.Itoa(n)), 0600))
}
