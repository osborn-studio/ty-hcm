// 生成的 Wire 服务必须在真实密钥登记下完成材料守卫和分块互斥装配。
package main

import (
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// wireKeyRow 与库外正式登记保持同一结构，密钥只存在于本例临时文件。
type wireKeyRow struct {
	Item                  string // 合成材料用途。
	envelope.EnvelopeKeys        // 本例随机密钥及校验值。
}

// TestPersonnelMaterialWireGenerated 生成注入器使用正式材料提供器，缺依赖时在启动前停止。
func TestPersonnelMaterialWireGenerated(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	t.Setenv("PLAT_PER_KEYS_FILE", wireKeyFile(t, "NOTE", "ASSET"))
	bundle, err := wireServer(db.Client, rand.Text()[:16], directory.BooksMode)
	if err != nil || bundle.Server == nil || bundle.Platform == nil || bundle.Platform.Materials == nil {
		t.Fatal("生成 Wire 的材料装配不完整", err)
	}
}

// wireKeyFile 用受限私有文件登记本例企业密钥，不读取任何既有密钥材料。
func wireKeyFile(t *testing.T, items ...string) string {
	t.Helper()
	rows := make([]wireKeyRow, 0, len(items))
	for _, item := range items {
		var k envelope.EnvelopeKeys
		k.Tenant, k.Version = 1, 1
		_, _ = rand.Read(k.SealKey[:])
		_, _ = rand.Read(k.MatchKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, wireKeyRow{Item: item, EnvelopeKeys: k})
	}
	// 与正式库外登记采用同一 JSON 结构。
	body, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "synthetic-keys.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
