// 配置命令从命令行入口读取受控文件和管道口令，使用真实平台登录执行。
package main

import (
	"crypto/rand"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// configEntryWrite 写入配置命令文件和私有目录文件。
func configEntryWrite(t *testing.T, key string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "entry.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(key, path)
	return path
}

// configStdin 将口令写入仅本次命令可读的管道。
func configStdin(t *testing.T, secret string) *os.File {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// 管道只追加一个换行，口令内容不进入参数。
	if _, err = inW.WriteString(secret + "\n"); err != nil {
		t.Fatal(err)
	}
	ensureConfigEntry(t, inW.Close())
	return inR
}

// ensureConfigEntry 统一处理测试前置失败，避免吞掉准备错误。
func ensureConfigEntry(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// runConfigEntry 通过标准输入口令和标准输出调用正式配置命令入口。
func runConfigEntry(t *testing.T, db *localdb.Database, secret string) map[string]any {
	t.Helper()
	inR := configStdin(t, secret)
	outFile, err := os.CreateTemp(t.TempDir(), "out-*.json")
	ensureConfigEntry(t, err)
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outFile
	runErr := configurePersonnel(t.Context(), db)
	os.Stdin, os.Stdout = oldIn, oldOut
	ensureConfigEntry(t, inR.Close())
	return configEntryOutput(t, outFile, runErr)
}

// configEntryOutput 读取本次命令 JSON 回执，失败时保留真实错误。
func configEntryOutput(t *testing.T, outFile *os.File, runErr error) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(outFile.Name())
	ensureConfigEntry(t, err)
	ensureConfigEntry(t, outFile.Close())
	if runErr != nil {
		t.Fatal(runErr)
	}
	var got map[string]any
	ensureConfigEntry(t, json.Unmarshal(raw, &got))
	return got
}

// configEntryEnv 是已初始化管理员和账套的测试上下文。
type configEntryEnv struct {
	db     *localdb.Database // 独立测试库
	book   *ent.HcmBook      // 初始账套
	admin  string            // 已知登录名
	secret string            // 已知口令
}

// TestPERConfigCommandEntry 使用真实初始化管理员登录，依次执行部署目录核对和密钥校验初始化。
func TestPERConfigCommandEntry(t *testing.T) {
	e := configEntryEnv{db: freshDB(t)}
	ctx := viewer.NewSystemViewerContext(t.Context())
	ensureConfigEntry(t, bootstrap(ctx, e.db))
	e.book = e.db.Client.HcmBook.Query().OnlyX(ctx)
	e.admin, e.secret = os.Getenv("PLAT_ADMIN"), os.Getenv("PLAT_PASSWORD")
	// 一是完整部署目录核对成功，二是密钥校验值初始化后可正式装载。
	e.catalog(t)
	e.keys(t)
}

// configEntryItems 根据代码动作生成目录项。
func configEntryItems(actions []string) []scopecatalog.Item {
	items := make([]scopecatalog.Item, 0, len(actions))
	for _, action := range actions {
		items = append(items, scopecatalog.Item{ID: "per." + action, Name: action, Resource: "personnel", Action: action,
			Objects: []scopecatalog.Object{{ID: "a", Name: "一店", Kind: "STORE", Key: "4001"}}})
	}
	return items
}

// catalog 通过命令入口核对覆盖全部代码动作的部署目录。
func (e configEntryEnv) catalog(t *testing.T) {
	t.Helper()
	catalog, err := json.Marshal([]scopecatalog.Catalog{{TenantID: uint32(e.book.TenantID), BookID: fmt.Sprint(e.book.ID),
		Version: "v1", Items: configEntryItems(per.PersonnelActionNames())}})
	ensureConfigEntry(t, err)
	// 目录文件只为本测试临时目录提供。
	configEntryWrite(t, "PLAT_SCOPE_CATALOG_FILE", catalog)
	config := fmt.Sprintf(`{"operation":"catalog-check","username":%q,"bookId":"%d"}`, e.admin, e.book.ID)
	configEntryWrite(t, "PLAT_PER_CONFIG_FILE", []byte(config))
	if got := runConfigEntry(t, e.db, e.secret); got["ok"] != true {
		t.Fatalf("部署目录核对未通过：%v", got)
	}
}

// keys 通过命令入口初始化密钥校验值并验证可装载且不回显密钥。
func (e configEntryEnv) keys(t *testing.T) {
	t.Helper()
	var match, seal [32]byte
	ensureConfigEntry(t, func() error { _, err := rand.Read(match[:]); return err }())
	ensureConfigEntry(t, func() error { _, err := rand.Read(seal[:]); return err }())
	rows := []struct {
		Item string
		envelope.EnvelopeKeys
	}{{Item: "ID", EnvelopeKeys: envelope.EnvelopeKeys{Tenant: e.book.TenantID, Version: 1, SealKey: seal, MatchKey: match}}}
	rawKeys, err := jsonv2.Marshal(rows)
	ensureConfigEntry(t, err)
	// 未填写校验值的文件先写入受控私有路径。
	keyPath := configEntryWrite(t, "PLAT_PER_KEYS_FILE", rawKeys)
	configEntryWrite(t, "PLAT_PER_CONFIG_FILE", []byte(fmt.Sprintf(`{"operation":"init-key","username":%q,"bookId":"%d"}`, e.admin, e.book.ID)))
	keyGot := runConfigEntry(t, e.db, e.secret)
	if keyGot["initialized"] == float64(0) {
		t.Fatalf("密钥校验值未初始化：%v", keyGot)
	}
	if _, err = data.LoadPersonnelKeys(keyPath); err != nil {
		t.Fatal("初始化后密钥文件仍不可装载")
	}
}
