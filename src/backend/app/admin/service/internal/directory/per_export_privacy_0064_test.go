// P80、P83 在原始工作包含受限值时真正生成并领取，只应出现筛选命中的乙公司一行。
package directory

import (
	"archive/zip"
	"bytes"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"io"
	"slices"
	"testing"
)

// restricted64 合成标记覆盖四类不可导出原文，逐个检查所有压缩部件。
func restricted64() map[string]string {
	return map[string]string{"document": "DOC777123", "bankCard": "6222998899000011", "salary": "72541.29", "photo": "portrait-ref-729"}
}

// TestPER0064RestrictedFile 甲乙同人，筛选乙后只有乙工号和乙公司，实际文件不含甲标签及四类受限值。
func TestPER0064RestrictedFile(t *testing.T) {
	f := configuredFile64(t, scope64(t))
	if e := f.job.readOriginal(); e != nil {
		t.Fatal(e)
	}
	if e := f.work(func(x *rosterSession) error { return x.finishExport(f.access(), f.job) }); e != nil {
		t.Fatal(e)
	}
	raw, e := f.retrieve()
	if e != nil {
		t.Fatal(e)
	}
	// 工作簿可见值和内部零散部件分别核对。
	book, e := perfile.ReadWorkbook(raw)
	if e != nil || len(book) != 1 || len(book[0].Rows) != 2 || !slices.Equal(book[0].Rows[1], []string{"0008", "公司乙"}) {
		t.Fatal("范围未裁剪", e)
	}
	inspectArchive64(t, raw)
	f.revoked(t)
}

// scope64 整体可见两个公司，实际按乙店筛选且两份工作只算一人。
func scope64(t *testing.T) *exportTrial {
	t.Helper()
	x := trialExport(t)
	x.grant.Basis.Works[1].Root = x.grant.Basis.Works[0].Root
	for _, w := range x.grant.Basis.Works {
		for k, v := range restricted64() {
			w.Fields[k] = v
		}
	}
	// 固定乙店的查询版本，生成和领取都沿用该范围。
	q := per.DailyQuery{Filters: map[string]string{"store": "乙"}, Size: 1}
	page, err := x.grant.Basis.Page(q)
	if err != nil || len(page.Items) != 1 {
		t.Fatal("乙店人数错误", err)
	}
	q.Snapshot = page.Snapshot
	x.request = DailyExport{Query: q, Fields: []string{"staffNo", "company"}}
	return x
}

// readPart64 检查压缩部件的读取及关闭错误，避免空内容造成误判。
func readPart64(t *testing.T, part *zip.File) []byte {
	t.Helper()
	r, e := part.Open()
	if e != nil {
		t.Fatal(e)
	}
	buf, e := io.ReadAll(r)
	if err := r.Close(); err != nil || e != nil {
		t.Fatal("读取部件", e, err)
	}
	return buf
}

// inspectArchive64 直接按下载字节读取每个部件，不能只检查默认工作表。
func inspectArchive64(t *testing.T, raw []byte) {
	t.Helper()
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	bad := restricted64()
	bad["company"] = "公司甲"
	bad["staffNo"] = "0007"
	for _, part := range z.File {
		buf := readPart64(t, part)
		// 即使不在可见表格内也不得保留隐藏原值。
		for k, v := range bad {
			if bytes.Contains(buf, []byte(v)) {
				t.Fatal("多出受限值", k)
			}
		}
	}
}

// TestPER0064RoleColumns 经办与店长即使有单独的原文权，仍不能把受限资料投影为可选列。
func TestPER0064RoleColumns(t *testing.T) {
	for _, role := range []string{"handle", "storeView"} {
		r := rows61()[0]
		r.Request.Action, r.Grants[0].Action = role, role
		for key, v := range restricted64() {
			r.Work.Fields[key] = v
			r.Grants[0].Fields[key] = []string{"read"}
		}
		w, ok := r.visible(per.InitialFieldMatrix())
		if !ok || w.Fields["staffNo"] != "0007" {
			t.Fatal("缺少真实可见工作", role)
		}
		// 拒绝列不能以空值补位或绕过模板直接发起。
		for key := range restricted64() {
			if _, ok = w.Fields[key]; ok {
				t.Fatal("原文进入名册", key)
			}
			if _, err := perfile.DailyColumns([]string{"staffNo", key}); err == nil {
				t.Fatal("受限列可选", key)
			}
		}
	}
}
