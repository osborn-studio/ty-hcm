// 在册档案必须经名单正式入口补缺，不得重复建人、任职、现卡或号主。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPER0060FormalSupplement 在册员工补入新公司时只增缺的任职，原卡、原职和原号归属不变。
func TestPER0060FormalSupplement(t *testing.T) {
	x := startFormal0037(t)
	first := openFirst60(t, x)
	// 第二家公司规则仍是双签准备；规则发布正式入口尚由 756044-cfg 建设，此处仅用现有内部命令准备。
	x.secondCompany0037(t)
	x.secondPolicy0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co2", "enabledFrom": x.day})
	before := snapshotSupplement60(t, x)
	payload := supplementFile60(t, x, openingRow60("0008", "co1", "post1", "6800.00", "2020-01-02"), openingRow60("0009", "co2", "post2", "4275.00", "2022-06-15"))
	sent := submitSupplement60(t, x, payload)
	reviewSupplement60(t, x, sent)
	after := snapshotSupplement60(t, x)
	// 原公司现值、任职、待遇、号主及工号用途必须逐项保持原样。
	require.Equal(t, before.profiles, after.profiles)
	require.Equal(t, before.jobs, after.jobs)
	require.Equal(t, before.segments, after.segments)
	require.Equal(t, before.pays, after.pays)
	require.Equal(t, before.owners, after.owners)
	require.Equal(t, before.identifiers, after.identifiers)
	require.Equal(t, before.uses, after.uses)
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerStaffOwner.Query().CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
	second := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(x.ctx)
	require.Equal(t, first.PersonID, second.PersonID)
	require.Equal(t, "0009", x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co2")).OnlyX(x.ctx).StaffNo)
}

// TestPER0060FormalDuplicate 已在册人员原样重传只回原结果，不重复建档或改写现值。
func TestPER0060FormalDuplicate(t *testing.T) {
	x := startFormal0037(t)
	openFirst60(t, x)
	before := snapshotSupplement60(t, x)
	payload := supplementFile60(t, x, openingRow60("0008", "co1", "post1", "6800.00", "2020-01-02"))
	sent := submitSupplement60(t, x, payload)
	reviewSupplement60(t, x, sent)
	after := snapshotSupplement60(t, x)
	require.Equal(t, before.profiles, after.profiles)
	require.Equal(t, before.jobs, after.jobs)
	require.Equal(t, before.segments, after.segments)
	require.Equal(t, before.pays, after.pays)
	require.Equal(t, before.owners, after.owners)
	require.Equal(t, before.identifiers, after.identifiers)
	require.Equal(t, before.uses, after.uses)
	require.Equal(t, 1, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
}

// supplementRows60 一次在册补缺覆盖的原始事实，均为只读快照。
type supplementRows60 struct {
	profiles    []*ent.HcmPerProfile
	jobs        []*ent.HcmPerEmployment
	segments    []*ent.HcmPerSegment
	pays        []*ent.HcmPerPay
	owners      []*ent.HcmPerStaffOwner
	identifiers []*ent.HcmPerIdentifier
	uses        []*ent.HcmPerStaffUse
}

// snapshotSupplement60 只取原公司档案和全部资料现值，锁外仅用于对照前后未变项。
func snapshotSupplement60(t *testing.T, x *formal0037) supplementRows60 {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	jobs := db.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co1")).AllX(ctx)
	ids := make([]int64, len(jobs))
	for i, job := range jobs {
		ids[i] = job.ID
	}
	return supplementRows60{
		profiles:    db.HcmPerProfile.Query().AllX(ctx),
		jobs:        jobs,
		segments:    db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentIDIn(ids...)).AllX(ctx),
		pays:        db.HcmPerPay.Query().Where(hcmperpay.EmploymentIDIn(ids...)).AllX(ctx),
		owners:      db.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co1")).AllX(ctx),
		identifiers: db.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co1")).AllX(ctx),
		uses:        db.HcmPerStaffUse.Query().Where(hcmperstaffuse.CompanyKey("co1")).AllX(ctx),
	}
}

// openingRow60 复用已核准表头写出一行，既存共用值和原号逐字保留。
func openingRow60(number, company, position, salary, hired string) []string {
	return []string{"合成上级", "13800000001", "其他", "000007", number, company, "4001", "4001", position, "全职", "pay2", salary, "合成银行", "000000000001", hired, "正式", "", "是", "是", ""}
}

// supplementFile60 只按已签认启用模板打包，不再次发布模板或启用规则。
func supplementFile60(t *testing.T, _ *formal0037, rows ...[]string) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	sheets[0].Rows = append(sheets[0].Rows, rows...)
	raw, err = perfile.Workbook(sheets)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// submitSupplement60 经正式启用入口预检并提交，返回原组凭据。
func submitSupplement60(t *testing.T, x *formal0037, content string) object {
	t.Helper()
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": content}
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	require.Equal(t, "PENDING", sent["state"])
	require.Equal(t, sent, x.reader.call(t, openingPath60+"submit", q, 200))
	return sent
}

// reviewSupplement60 独立核对后的重复决定只回读原结果，不重复建档。
func reviewSupplement60(t *testing.T, x *formal0037, sent object) {
	t.Helper()
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
}
