// P24 从上传声明与物理原件进入真实受理事务，业务表不得出现部分结果。
package data

import (
	"archive/zip"
	"bytes"
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// TestPER0057RejectedOrder 非法文件与缺少签认的模板均不能交到开户或发单器。
func TestPER0057RejectedOrder(t *testing.T) {
	r, ctx, _ := fixture20(t)
	r.Store.Session.SelectionEnabled, r.Store.Session.Choice = true, chosen59(2)
	before := orderCounts57(ctx, r.Store.DB)
	p := plan20([]byte("oversize"))
	p.Size, p.Category, p.Extension = per.MaterialLimit+1, "IMPORT", "xlsx"
	if _, err := r.Begin(ctx, p); err == nil {
		t.Fatal("超限登记")
	}
	// 先以含公式的工作簿提交，再换无签认的合规模板。
	deniedOrder57(t, ctx, r, badFormula57(t))
	if got := orderCounts57(ctx, r.Store.DB); got != before {
		t.Fatal("非法表产生业务记录")
	}
	unsignedOrder57(t, ctx, r)
	if got := orderCounts57(ctx, r.Store.DB); got != before {
		t.Fatal("未签认模板产生业务记录")
	}
}

// orderCounts57 仅签收原件可有暂存记录，原单、登记、账号和正式人员不能变化。
func orderCounts57(ctx context.Context, db *ent.Client) [5]int {
	return [5]int{db.User.Query().CountX(ctx), db.HcmPerRegistration.Query().CountX(ctx), db.HcmCase.Query().CountX(ctx), db.HcmPerDocket.Query().CountX(ctx), db.HcmPerPerson.Query().CountX(ctx)}
}

// baseArchive57 从原版模板取得完整部件目录。
func baseArchive57(t *testing.T) *zip.Reader {
	t.Helper()
	raw, err := perfile.HireLayout.Template([]string{"0001"})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// badFormula57 在真实模板中放入公式节点，保留合法目录、单表和完整压缩包。
func badFormula57(t *testing.T) []byte {
	t.Helper()
	z := baseArchive57(t)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	// 除第一张表外，保留原压缩条目及校验信息。
	for _, f := range z.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			formulaSheet57(t, f, w)
			continue
		}
		if err := w.Copy(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// sheetXML57 在改动前完整读出模板工作表并检查关闭结果。
func sheetXML57(t *testing.T, f *zip.File) []byte {
	t.Helper()
	r, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	if e := r.Close(); err != nil || e != nil {
		t.Fatal("读取模板", err, e)
	}
	return buf.Bytes()
}

// formulaSheet57 只改本地生成的登记号单元格。
func formulaSheet57(t *testing.T, f *zip.File, w *zip.Writer) {
	t.Helper()
	raw := sheetXML57(t, f)
	// 验证确实改到目标单元格。
	start := bytes.Index(raw, []byte(`<c r="A2"`))
	if start < 0 {
		t.Fatal("登记号单元格不存在")
	}
	stop := bytes.Index(raw[start:], []byte("</c>"))
	if stop < 0 {
		t.Fatal("缺单元格结尾")
	}
	// 替换完整的单元格，保留所在行的其他字段。
	out, err := w.Create(f.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = out.Write(bytes.Replace(raw, raw[start:start+stop], []byte(`<c r="A2"><f>1</f><v>1</v>`), 1)); err != nil {
		t.Fatal(err)
	}
}

// deniedOrder57 调用真实原件处理直到工作簿结构拒绝。
func deniedOrder57(t *testing.T, ctx context.Context, r UploadRepo, raw []byte) {
	t.Helper()
	p := plan20(raw)
	p.Category, p.Extension, p.Binding = "IMPORT", "xlsx", 9
	begin20(t, ctx, r, p)
	if _, err := r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	op := importOrder59(t, p, &calls)
	out := r.TryImport(ctx, p, op)
	if out.Err != roles.ErrInvalid || !out.RolledBack || calls < 2 {
		t.Fatal("未在原件解析时拒绝", out)
	}
}

// unsignedPlan57 签收一份格式正常的模板，避免结构错误先于版本校验。
func unsignedPlan57(t *testing.T, ctx context.Context, r UploadRepo) UploadPlan {
	t.Helper()
	raw, err := perfile.HireLayout.Template([]string{"0002"})
	if err != nil {
		t.Fatal(err)
	}
	p := plan20(raw)
	p.Category, p.Extension, p.Binding, p.Command = "IMPORT", "xlsx", 9, 6
	begin20(t, ctx, r, p)
	if _, err = r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	return p
}

// unsignedOrder57 正式择期查询没有本模板的核准记录，不能进入发单。
func unsignedOrder57(t *testing.T, ctx context.Context, r UploadRepo) {
	t.Helper()
	p := unsignedPlan57(t, ctx, r)
	calls := 0
	op := importOrder59(t, p, &calls)
	checked := false
	op.Run = func(c context.Context, tx *ent.Tx, _ roles.AccountSnapshot, _ *ImportSource) error {
		checked = true
		_, e := perstore.LoadImportTemplate(c, tx.Client(), perstore.Lookup{Tenant: 1, Book: 2, Key: "unsigned", Day: time.Now().UTC()}, perfile.HireLayout)
		return e
	}
	if out := r.TryImport(ctx, p, op); out.Err == nil || !out.RolledBack || !checked {
		t.Fatal("未核签认", out)
	}
}
