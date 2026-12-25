// 安装交接记录只包含结构和版本信息，禁止写出账号、人员明文和签名材料。
package localdb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestPER0003Registry 持久安装必须产出可回读的版本、实际指纹、企业账面及校验结果。
func TestPER0003Registry(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	path := filepath.Join(t.TempDir(), "result.json")
	t.Setenv("PLAT_PER_RECEIPT", path)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("登记安装失败")
	}
	checkPERResult(t, path, p.Installed)
	if d.Prepare(t.Context()) == nil {
		t.Fatal("安装回执被重用")
	}
}

// checkPERResult 校验实际写出的受控结构。
func checkPERResult(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	var result struct {
		Version, Stage, Fingerprint string
		Verified                    bool
		Tenants                     []any
	}
	if err != nil || json.Unmarshal(data, &result) != nil || result.Version != "0010" || result.Stage != "0010" || result.Fingerprint != want || !result.Verified || result.Tenants == nil {
		t.Fatal("未登记安装结果")
	}

}
