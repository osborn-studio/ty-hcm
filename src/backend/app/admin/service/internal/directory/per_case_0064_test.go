// 使用批量授权替身按阶段撤回或增加可见行，实际生成、下载和解包。
package directory

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportTrial 模拟每次调用独立取回的范围，禁用测试外的持久化。
type exportTrial struct {
	request DailyExport      // 原预览
	grant   ExportProjection // 当前获准范围
	now     time.Time        // 发起时刻
	phases  []string         // 完整授权调用记录
	deny    string           // 撤回的动作
}

// trialExport 仅展示第一页，另一个人也应被导出。
func trialExport(t *testing.T) *exportTrial {
	t.Helper()
	a, b := rosterSample(1, 1, "甲", "0007"), rosterSample(2, 2, "乙", "0008")
	b.Root = "人员乙"
	a.Fields["phone"], b.Fields["phone"] = "00012345", "00023456"
	basis := rosterBasis(a, b)
	q := per.DailyQuery{Size: 1}
	p, err := basis.Page(q)
	if err != nil || len(p.Items) != 1 {
		t.Fatal("首页")
	}
	// 预览使用本例专用的空白额度目录。
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	quota := perstore.ExportQuota{Tenant: 1, Book: 2, Person: "合成人甲", Now: time.Unix(1800000000, 0)}
	q.Snapshot = p.Snapshot
	return &exportTrial{request: DailyExport{Query: q, Fields: []string{"staffNo", "phone"}}, grant: ExportProjection{Quota: quota, Basis: basis, Coverage: []string{"甲", "乙"}}, now: time.Unix(1800000000, 0)}
}

// check 替代 0012 逐动作重新授权和 0019 原文核验。
func (x *exportTrial) check(phase string, _ per.DailyQuery, _ []string) (ExportProjection, error) {
	x.phases = append(x.phases, phase)
	if phase == x.deny {
		return ExportProjection{}, roles.ErrForbidden
	}
	return x.grant, nil
}

// TestPER0064Preview 缩范围后再预览，只返回已命中的公司与工号。
func TestPER0064Preview(t *testing.T) {
	x := trialExport(t)
	q := x.request.Query
	q.Filters = map[string]string{"store": "乙"}
	q.Snapshot = ""
	p, err := x.grant.Basis.Page(q)
	if err != nil {
		t.Fatal(err)
	}
	// 沿用名单的筛选依据。
	q.Snapshot = p.Snapshot
	x.request.Query = q
	preview, err := x.request.Preview(x.check)
	if err != nil || len(preview) != 1 || preview[0] != [2]string{"公司乙", "0008"} {
		t.Fatal("预览越权", err)
	}
}

// TestPER0064Freeze 冻结所有命中行，换列、增权及后续翻页不能改变原文件。
func TestPER0064Freeze(t *testing.T) {
	x := trialExport(t)
	frozen, err := x.request.Freeze(x.now, x.check)
	if err != nil {
		t.Fatal(err)
	}
	// 替换外部请求并增权，不进入冻结文件。
	x.request.Fields[1] = "name"
	more := rosterSample(3, 3, "丙", "0009")
	more.Root = "人员丙"
	x.grant.Basis.Works = append(x.grant.Basis.Works, more)
	x.grant.Coverage = append(x.grant.Coverage, "丙")
	x.grant.Basis.Epoch = "新增授权"
	file, err := frozen.Generate(x.now.Add(time.Second), x.check)
	if err != nil {
		t.Fatal(err)
	}
	checkFrozenWorkbook(t, x, file)
}

// checkFrozenWorkbook 增权不补列、不加行，下载前还需复核本人及授权。
func checkFrozenWorkbook(t *testing.T, x *exportTrial, file *DailyFile) {
	t.Helper()
	raw, err := file.Download(x.now.Add(time.Hour), x.check)
	if err != nil || !slices.Equal(x.phases, []string{"CREATE", "GENERATE", "DOWNLOAD"}) {
		t.Fatal("未三次验权", err)
	}
	book, err := perfile.ReadWorkbook(raw)
	if err != nil || len(book) != 1 || len(book[0].Rows) != 3 {
		t.Fatal("全量筛选", err)
	}
	// 冻结原始列序，手机号保留前零。
	for i, row := range [][]string{{"工号", "手机号"}, {"0007", "00012345"}, {"0008", "00023456"}} {
		if !slices.Equal(book[0].Rows[i], row) {
			t.Fatal("更换冻结内容", i)
		}
	}
	if bytes.Contains([]byte(file.Name()), []byte("0007")) {
		t.Fatal("文件名含工号")
	}
}

// TestPER0064Mixed 任何原行缺列拒绝，缩减列后才可申请。
func TestPER0064Mixed(t *testing.T) {
	x := trialExport(t)
	delete(x.grant.Basis.Works[1].Fields, "phone")
	if _, err := x.request.Freeze(x.now, x.check); err == nil {
		t.Fatal("混合授权放行")
	}
	x.request.Fields = []string{"staffNo"}
	if _, err := x.request.Freeze(x.now, x.check); err != nil {
		t.Fatal("减列后仍拒绝", err)
	}
	// 只要快照失效便需重看名册。
	x.request.Query.Snapshot = "过期"
	if _, err := x.request.Freeze(x.now, x.check); err == nil {
		t.Fatal("过期快照被采纳")
	}
}

// TestPER0064Revoke 发起、生成和下载各自的授权都不能跳过。
func TestPER0064Revoke(t *testing.T) {
	x := trialExport(t)
	x.deny = "CREATE"
	if _, err := x.request.Freeze(x.now, x.check); err == nil {
		t.Fatal("发起越权")
	}
	// 仅撤回生成阶段的权限。
	x.deny = "GENERATE"
	frozen, err := x.request.Freeze(x.now, x.check)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = frozen.Generate(x.now, x.check); err == nil {
		t.Fatal("撤权仍生成")
	}
	checkDownloadDenied(t, x, frozen)
}

// checkDownloadDenied 发起和生成均已放行但当前缺少下载权。
func checkDownloadDenied(t *testing.T, x *exportTrial, frozen *FrozenRoster) {
	t.Helper()
	x.deny = "DOWNLOAD"
	file, err := frozen.Generate(x.now, x.check)
	if err != nil {
		t.Fatal(err)
	}
	if data, e := file.Download(x.now, x.check); e == nil || len(data) != 0 {
		t.Fatal("仅有导出权即下载")
	}
}

// TestPER0064Expiry 只给本人且沿用原截止，缩权和篡改原件不返回任何字节。
func TestPER0064Expiry(t *testing.T) {
	x := trialExport(t)
	frozen, err := x.request.Freeze(x.now, x.check)
	if err != nil {
		t.Fatal(err)
	}
	file, err := frozen.Generate(x.now.Add(time.Hour), x.check)
	if err != nil {
		t.Fatal(err)
	}
	// 绝对时钟在 24 小时整失效。
	if _, err = file.Download(x.now.Add(24*time.Hour), x.check); err == nil {
		t.Fatal("续期")
	}
	x.grant.Basis.Principal = "异人"
	if _, err = file.Download(x.now.Add(time.Hour), x.check); err == nil {
		t.Fatal("换人")
	}
	checkFileScope(t, x, file)
}

// checkFileScope 还原本人后分别检查范围和完整性。
func checkFileScope(t *testing.T, x *exportTrial, file *DailyFile) {
	t.Helper()
	var err error
	x.grant.Basis.Principal = "本人绑定"
	x.grant.Coverage = []string{"甲"}
	if _, err = file.Download(x.now.Add(time.Hour), x.check); err == nil {
		t.Fatal("缩权")
	}
	x.grant.Coverage = []string{"甲", "乙"}
	file.raw[0] ^= 1
	if _, err = file.Download(x.now.Add(time.Hour), x.check); err == nil {
		t.Fatal("文件被替换")
	}
}

// TestPER0064Legacy 即使旧名册允许查看，非新版列也禁止导出。
func TestPER0064Legacy(t *testing.T) {
	for _, k := range []string{"personNo", "employmentNo", "segmentNo", "caseId", "note", "revisionNo", "appliedAt", "first", "last", "kind"} {
		if _, err := rosterExportOrder([]string{"staffNo", k}); err == nil {
			t.Errorf("旧列 %s 可出", k)
		}
	}
}

// TestPER0064PreviewLimit 变更筛选也要共用同一主体的预览额度。
func TestPER0064PreviewLimit(t *testing.T) {
	x := trialExport(t)
	for i := 0; i < 60; i++ {
		if _, err := x.request.Preview(x.check); err != nil {
			t.Fatal(i, err)
		}
	}
	x.request.Query.Size = 2
	_, err := x.request.Preview(x.check)
	if wait, ok := ExportWait(err); !ok || wait != time.Minute {
		t.Fatal("预览未限流", wait, err)
	}
}
