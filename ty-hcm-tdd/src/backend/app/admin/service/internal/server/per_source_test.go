// 在隔离库核准来源版本，来源文件只含合成的业务标识。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// matchEnv 在同一隔离库分别保留管理员与经办人。
type matchEnv struct {
	store    string       // 目录中的一店键
	*fixture              // 管理夹具
	reader   *fixture     // 合成查重经办人
	book     *ent.HcmBook // 经办账套
	dir      string       // 受控来源副本
}

// newMatchEnv 只授予一店的查重权限。
func newMatchEnv(t *testing.T) *matchEnv {
	t.Helper()
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "match")
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return &matchEnv{"S1", f, directLogin(t, f, login), book, dir}
}

// digestSpec 使用确定顺序的合成对象，生产侧须能处理 JSONB 的顺序变化。
func digestSpec(t *testing.T, in object) ([]byte, string) {
	t.Helper()
	raw, err := json.Marshal(in)
	ensure(t, err)
	return raw, fmt.Sprintf("%x", sha256.Sum256(raw))
}

// policy 写入已核准的版本，摘要按配置正文计算。
func (m *matchEnv) policy(t *testing.T, kind, key string, spec object) *ent.HcmPerPolicy {
	t.Helper()
	raw, sum := digestSpec(t, spec)
	ctx := viewer.NewSystemViewerContext(t.Context())
	return m.db.Client.HcmPerPolicy.Create().SetTenantID(m.book.TenantID).SetKind(kind).
		SetPolicyKey(key).SetRevisionNo(1).SetValidFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).
		SetApprovalRef("proof-" + key).SetDigest(sum).SetSpec(raw).SaveX(ctx)
}

// approve 以独立审批记录定位受控文件，不能按浏览器提供的文件名取件。
func (m *matchEnv) approve(t *testing.T, key string, row object) string {
	t.Helper()
	raw, sum := digestSpec(t, row)
	file := filepath.Join(m.dir, sum+".json")
	ensure(t, os.WriteFile(file, raw, 0600))
	// 同时冻结来源范围与责任人。
	m.policy(t, "APPROVAL", key, object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(m.book.ID), "store": m.store,
		"company": "co1", "fileDigest": sum, "domain": "ext", "matchRule": "check", "numberRule": "people"})
	return file
}

// sourceRow 有核验标识且没有历史编号的新增人员。
func sourceRow() object {
	return object{"name": "合成员工", "verified": strings.Repeat("c", 64), "documentType": "test", "external": "0007"}
}

// TestPERMatchPreview 只读预览和来源文件损坏时均不能写人员。
func TestPERMatchPreview(t *testing.T) {
	m := newMatchEnv(t)
	m.matchRule(t)
	file := m.approve(t, "row-a", sourceRow())
	got := m.reader.call(t, perMatchPath, matchRequest(), 200)
	// 未命中仍需另行独立确认。
	if got["outcome"] != "NONE" {
		t.Fatal("应明确返回未命中")
	}
	ensure(t, os.WriteFile(file, []byte("{}"), 0600))
	m.reader.call(t, perMatchPath, matchRequest(), 503)
	// 所有查重行为均不能消耗永久号。
	ctx := viewer.NewSystemViewerContext(t.Context())
	if m.db.Client.HcmPerPerson.Query().CountX(ctx) != 0 || m.db.Client.HcmPerCounter.Query().CountX(ctx) != 0 {
		t.Fatal("只读预览新增人员或占用了序列")
	}
}

// TestPERMatchInvalidSource 不能把凭证尾号、缺失旧号期间和过长来源号识别为新人。
func TestPERMatchInvalidSource(t *testing.T) {
	m := newMatchEnv(t)
	m.matchRule(t)
	// 每种不合格输入都有独立的核准文件与版本。
	for field, value := range (object{"verified": "1234", "staffNo": "0007", "external": strings.Repeat("x", 65), "unapproved": "x"}) {
		row := sourceRow()
		row[field] = value
		key := "row-" + field
		m.approve(t, key, row)
		q := matchRequest()
		q["sourceKey"] = key
		m.reader.call(t, perMatchPath, q, 409)
	}
}
