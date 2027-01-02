// 在册档案必须经名单正式入口补缺，不得重复建人、任职、现卡或号主。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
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

// openingSpec60 描述启用模板中一行人事安排及真实日期。
type openingSpec60 struct {
	number, company, position, salary, hired string
}

// TestPER0060FormalSupplement 在册员工补入新公司时只增缺的任职，原卡、原职和原号归属不变。
func TestPER0060FormalSupplement(t *testing.T) {
	x := startFormal0037(t)
	first := openFirst60(t, x)
	// 第二家公司规则仍是双签准备；规则发布正式入口尚由 756044-cfg 建设，此处仅用现有内部命令准备。
	x.secondCompany0037(t)
	x.secondPolicy0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co2", "enabledFrom": x.day})
	before := snapshotSupplement60(t, x)
	rows := []openingSpec60{{"0008", "co1", "post1", "6800.00", "2020-01-02"}, {"0009", "co2", "post2", "4275.00", "2022-06-15"}}
	payload := supplementFile60(t, openingRow60(rows[0]), openingRow60(rows[1]))
	sent := submitSupplement60(t, x, payload)
	reviewSupplement60(t, x, sent)
	assertSupplementUnchanged60(t, before, snapshotSupplement60(t, x))
	assertSupplementAdded60(t, x, first.PersonID)
	assertOpeningShares60(t, x)
}

// TestPER0060FormalDuplicate 已在册人员原样重传不得另开原单或重复建档。
func TestPER0060FormalDuplicate(t *testing.T) {
	x := startFormal0037(t)
	openFirst60(t, x)
	before := snapshotSupplement60(t, x)
	beforeCounts := residueRows60(x)
	payload := supplementFile60(t, openingRow60(openingSpec60{"0008", "co1", "post1", "6800.00", "2020-01-02"}))
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": payload}
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	// 同内容已在册原单存在，提交必须冲突退出而不是重写现值。
	x.reader.call(t, openingPath60+"submit", q, 409)
	assertSupplementUnchanged60(t, before, snapshotSupplement60(t, x))
	require.Equal(t, beforeCounts, residueRows60(x))
	require.Equal(t, 1, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
}

// residueRows60 统计冲突重传不得新增的原单、分组、批次和命令残留。
func residueRows60(x *formal0037) []int {
	db, ctx := x.db.Client, x.ctx
	// 只统计本次启用链路新增的登记表，不改写既有历史行。
	return []int{
		db.HcmCase.Query().CountX(ctx),
		db.HcmPerDocket.Query().CountX(ctx),
		db.HcmPerGroup.Query().CountX(ctx),
		db.HcmPerBatch.Query().CountX(ctx),
		db.HcmPerItem.Query().CountX(ctx),
		db.HcmPerImportLine.Query().CountX(ctx),
		db.HcmCommand.Query().CountX(ctx),
		db.HcmPerEffect.Query().CountX(ctx),
	}
}

// assertSupplementUnchanged60 逐项核对原公司档案快照前后一致。
func assertSupplementUnchanged60(t *testing.T, before, after supplementRows60) {
	t.Helper()
	require.Equal(t, before.profiles, after.profiles)
	require.Equal(t, before.jobs, after.jobs)
	require.Equal(t, before.segments, after.segments)
	require.Equal(t, before.pays, after.pays)
	require.Equal(t, before.owners, after.owners)
	require.Equal(t, before.identifiers, after.identifiers)
	require.Equal(t, before.uses, after.uses)
}

// assertSupplementAdded60 核新增的只是缺的第二家公司任职和号主。
func assertSupplementAdded60(t *testing.T, x *formal0037, person int64) {
	t.Helper()
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerStaffOwner.Query().CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
	second := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(x.ctx)
	require.Equal(t, person, second.PersonID)
	require.Equal(t, "0009", x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co2")).OnlyX(x.ctx).StaffNo)
}

// supplementRows60 一次在册补缺覆盖的原始事实，均为只读规范投影。
type supplementRows60 struct {
	profiles    []string
	jobs        []string
	segments    []string
	pays        []string
	owners      []string
	identifiers []string
	uses        []string
}

// snapshotSupplement60 只取原公司档案和全部资料现值，锁外仅用于对照前后未变项。
func snapshotSupplement60(t *testing.T, x *formal0037) supplementRows60 {
	t.Helper()
	jobs := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co1")).AllX(x.ctx)
	// 任职段和待遇按原公司工作编号批量取回。
	ids := make([]int64, len(jobs))
	for i, job := range jobs {
		ids[i] = job.ID
	}
	return supplementRows60{
		profiles:    profileRows60(x),
		jobs:        jobRows60(x, jobs),
		segments:    segmentRows60(x, ids),
		pays:        payRows60(x, ids),
		owners:      ownerRows60(x),
		identifiers: identifierRows60(x),
		uses:        useRows60(x),
	}
}

// profileRows60 以稳定文本比较现值版号和密文引用。
func profileRows60(x *formal0037) []string {
	rows := x.db.Client.HcmPerProfile.Query().AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%d|%d|%s|%d|%v", r.ID, r.Version, r.PersonID, r.Edition, r.FieldCode, ptrVal60(r.SecretID), ptrVal60(r.ActiveUntil)))
	}
	return out
}

// segmentRows60 保留原公司任职段版号、岗位与起止。
func segmentRows60(x *formal0037, ids []int64) []string {
	rows := x.db.Client.HcmPerSegment.Query().Where(hcmpersegment.EmploymentIDIn(ids...)).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%d|%s|%s|%d|%s|%s|%s|%s|%v|%v|%d|%v", r.ID, r.Version, r.EmploymentID, r.SegmentNo, r.Kind, r.OrgID, r.PositionKey, r.QuotaKey, r.Fte, r.PayGroup, r.ValidFrom, r.ValidUntil, r.RevisionID, r.ReplacedBy))
	}
	return out
}

// payRows60 保留原公司待遇版号、金额引用和工资组。
func payRows60(x *formal0037, ids []int64) []string {
	rows := x.db.Client.HcmPerPay.Query().Where(hcmperpay.EmploymentIDIn(ids...)).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%s|%s|%s|%d|%d|%v|%v|%d|%v", r.ID, r.EmploymentID, r.PayGroup, r.Currency, r.UnitKey, r.PolicyID, r.AmountID, r.ValidFrom, r.ValidUntil, r.RevisionID, r.ReplacedBy))
	}
	return out
}

// jobRows60 保留原公司工作版号、入职日和原单归属。
func jobRows60(x *formal0037, rows []*ent.HcmPerEmployment) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%d|%s|%s|%v|%v|%v|%d|%d", r.ID, r.Version, r.PersonID, r.EmployerKey, r.EmploymentNo, r.HiredOn, r.ValidFrom, r.ValidUntil, r.OriginBookID, r.RevisionID))
	}
	return out
}

// ownerRows60 保留原公司号主及凭据。
func ownerRows60(x *formal0037) []string {
	rows := x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co1")).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%s|%s|%s|%s|%d", r.ID, r.CompanyKey, r.StaffNo, r.SubjectKey, r.ProofKey, r.RevisionID))
	}
	return out
}

// identifierRows60 保留原公司工号标识及工作归属。
func identifierRows60(x *formal0037) []string {
	rows := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co1")).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%s|%s|%s|%d|%d|%v|%v", r.ID, r.Version, r.Kind, r.Namespace, r.ValueKey, r.PersonID, r.RevisionID, r.ReplacedBy, r.ValidFrom))
	}
	return out
}

// useRows60 保留原公司工号用途及实际工作引用。
func useRows60(x *formal0037) []string {
	rows := x.db.Client.HcmPerStaffUse.Query().Where(hcmperstaffuse.CompanyKey("co1")).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%s|%s|%d|%d|%d|%d|%v|%v|%d", r.ID, r.Version, r.CompanyKey, r.Role, r.PersonID, ptrVal60(r.EmploymentID), r.OwnerID, ptrVal60(r.IdentifierID), r.ValidFrom, r.ValidUntil, r.RevisionID))
	}
	return out
}

// ptrVal60 空指针取零值，避免比较时输出地址。
func ptrVal60[T any](v *T) T {
	var zero T
	if v == nil {
		return zero
	}
	return *v
}

// openingRow60 复用已核准表头写出一行，既存共用值和原号逐字保留。
func openingRow60(spec openingSpec60) []string {
	return []string{"合成上级", "13800000001", "其他", "00ZK007", spec.number, spec.company, "4001", "4001", spec.position, "全职", "pay2", spec.salary, "合成银行", "000000000001", spec.hired, "正式", "", "是", "是", ""}
}

// supplementFile60 只按已签认启用模板打包，不再次发布模板或启用规则。
func supplementFile60(t *testing.T, rows ...[]string) string {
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
