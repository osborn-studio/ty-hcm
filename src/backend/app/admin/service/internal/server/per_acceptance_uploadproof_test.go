//go:build perlive && linux

// 本文件在真实上传计时前准备万人独立来源批准及其受控原件。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	// 批准记录使用 Ent 分块批量写入，避免逐行访问数据库。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
)

// perAcceptanceUploadProofs 在随机模式中准备一万条独立有效的来源批准。
func perAcceptanceUploadProofs(t *testing.T, m *matchEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	builds := make([]*ent.HcmPerPolicyCreate, 0, perAcceptanceUploadTotal)
	// 这里只生成原件和内存构造器，不在循环中访问数据库。
	for number := 1; number <= perAcceptanceUploadTotal; number++ {
		builds = append(builds, perAcceptanceUploadProof(t, m, number))
	}
	// 分块批量写入以控制单条语句的参数数量。
	for chunk := range slices.Chunk(builds, 500) {
		m.db.Client.HcmPerPolicy.CreateBulk(chunk...).ExecX(ctx)
	}
	// 一次聚合计数确认本批批准完整落库。
	count := m.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.Kind("APPROVAL"),
		hcmperpolicy.PolicyKeyHasPrefix("upload-")).CountX(ctx)
	if count != perAcceptanceUploadTotal {
		t.Fatal("独立来源批准数量不是一万")
	}
}

// perAcceptanceUploadProof 构造与受控原件摘要绑定的第一版批准。
func perAcceptanceUploadProof(t *testing.T, m *matchEnv, number int) *ent.HcmPerPolicyCreate {
	t.Helper()
	value := perAcceptanceUploadNumber(number)
	key := "upload-" + value
	sum := perAcceptanceUploadOriginal(t, m, value)
	spec := perAcceptanceUploadApprovalSpec(m, key, sum)
	raw, digest := digestSpec(t, spec)
	// 修订号一对应原始行中不带前导零的规范版本文本。
	return m.db.Client.HcmPerPolicy.Create().SetTenantID(m.book.TenantID).SetKind("APPROVAL").
		SetPolicyKey(key).SetRevisionNo(1).SetValidFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).
		SetApprovalRef("proof-" + key).SetDigest(digest).SetSpec(raw)
}

// perAcceptanceUploadOriginal 按真实 JSON 字节摘要命名保存受控原件。
func perAcceptanceUploadOriginal(t *testing.T, m *matchEnv, value string) string {
	t.Helper()
	raw, sum := digestSpec(t, perAcceptanceUploadSourceOriginal(value))
	// 文件名只能取自实际内容摘要，权限沿用既有来源夹具。
	file := filepath.Join(m.dir, sum+".json")
	ensure(t, os.WriteFile(file, raw, 0600))
	return sum
}

// perAcceptanceUploadSourceOriginal 为每个人生成合法且独立的来源内容。
func perAcceptanceUploadSourceOriginal(value string) object {
	row := sourceRow()
	row["name"] = "合成员工" + value
	row["external"] = value
	// 核验标识也是每人的独立完整摘要。
	row["verified"] = fmt.Sprintf("%x", sha256.Sum256([]byte("upload-verified-"+value)))
	return row
}

// perAcceptanceUploadApprovalSpec 冻结办理范围、责任人和真实文件摘要。
func perAcceptanceUploadApprovalSpec(m *matchEnv, key, sum string) object {
	return object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(m.book.ID),
		"store": m.store, "company": "co1", "fileDigest": sum, "domain": "ext",
		"matchRule": "check", "numberRule": "people"}
}

// perAcceptanceUploadNumber 以固定二十一位文本保留人员号的前导零。
func perAcceptanceUploadNumber(number int) string {
	return fmt.Sprintf("%021d", number)
}

// perAcceptanceUploadSourceRow 核对实际行的版本、长号及两类来源唯一性。
func perAcceptanceUploadSourceRow(t *testing.T, row []string, columns map[string]int, seen map[string]bool) {
	t.Helper()
	value, key := row[columns["人员号"]], row[columns["来源键"]]
	valid := len(value) == 21 && value[0] == '0' && key == "upload-"+value
	valid = valid && row[columns["来源版本"]] == perAcceptanceUploadVersion
	// 人员号和来源键分别判重，来源版本必须精确为规范文本一。
	if !valid || seen["person:"+value] || seen["source:"+key] {
		t.Fatal("来源行未保留规范版本、长号、前导零或唯一性")
	}
	seen["person:"+value], seen["source:"+key] = true, true
}
