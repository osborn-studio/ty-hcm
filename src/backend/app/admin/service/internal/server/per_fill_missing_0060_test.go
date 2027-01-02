// 在册档案缺项经正式启用入口只补缺失资料与待遇，原工作、原卡和原号保持不变。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/per"
)

// fieldSnapshot60 记录一项现值的版号、密文与生效截点，用于前后逐项比对。
type fieldSnapshot60 struct {
	profileID, version, edition, secretID int64
	uid, marker, digest                   string
	activeUntil                           *time.Time
}

// TestPER0060FormalFillProfile 缺手机和证件的旧档只补两项，现卡、工作和原号不变。
func TestPER0060FormalFillProfile(t *testing.T) {
	x, job := prepareMissing60(t, "PHONE", "ID")
	beforeCard := field60(t, x, job.PersonID, "CARD")
	beforeCore := coreRows60(t, x)
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	reviewSupplement60(t, x, sent)
	require.Equal(t, beforeCard, field60(t, x, job.PersonID, "CARD"))
	require.Equal(t, beforeCore, coreRows60(t, x))
	x.assertFieldRef60(t, job.PersonID, "PHONE", phoneRef60(t, x))
	x.assertFieldRef60(t, job.PersonID, "ID", markerRef60(t, x))
	assertFilledUses60(t, x, job, []string{"PHONE", "ID"})
}

// TestPER0060FormalFillCard 缺卡的旧档只补卡，原手机、证件、工资和原号不变。
func TestPER0060FormalFillCard(t *testing.T) {
	x, job := prepareMissing60(t, "CARD")
	beforePhone, beforeID := field60(t, x, job.PersonID, "PHONE"), field60(t, x, job.PersonID, "ID")
	beforePay, beforeCore := payRows60(x, []int64{job.ID}), coreRows60(t, x)
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	reviewSupplement60(t, x, sent)
	require.Equal(t, beforePhone, field60(t, x, job.PersonID, "PHONE"))
	require.Equal(t, beforeID, field60(t, x, job.PersonID, "ID"))
	require.Equal(t, beforePay, payRows60(x, []int64{job.ID}))
	require.Equal(t, beforeCore, coreRows60(t, x))
	x.assertFieldRef60(t, job.PersonID, "CARD", cardRef60(t, x))
	assertFilledUses60(t, x, job, []string{"CARD"})
}

// TestPER0060FormalFillPay 另一家公司缺薪旧档只补首版待遇，现卡和原两公司工作不变。
func TestPER0060FormalFillPay(t *testing.T) {
	x, job := prepareMissing60(t)
	legacy, beforeCo2 := legacyCo2Work60(t, x, job)
	beforeCo1 := snapshotCompany60(t, x, "co1")
	q := openingRequest60("rule-HISTORY-co2", supplementFile60(t, openingRow60(openingSpec60{"0009", "co2", "post2", "4275.00", "2022-06-15"})))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	reviewSupplement60(t, x, sent)
	assertSupplementUnchanged60(t, beforeCo1, snapshotCompany60(t, x, "co1"))
	require.Equal(t, beforeCo2, co2Rows60(t, x, legacy))
	assertFilledPay60(t, x, legacy, "4275.00")
	require.Equal(t, 4, x.db.Client.HcmPerProfile.Query().CountX(x.ctx))
}

// TestPER0060FormalFillRollback 补缺中途卡现值被阻断时，已写手机、证件和用途整笔回滚。
func TestPER0060FormalFillRollback(t *testing.T) {
	x, job := prepareMissing60(t, "PHONE", "ID", "CARD")
	q := openingRequest60("rule-HISTORY", supplementFile60(t, missingRow60()))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	blocked := insertBlockedCard60(t, x, job.PersonID)
	before := missingCounts60(t, x)
	x.checker.call(t, openingPath60+"review", openingCheck60(sent), 409)
	require.Equal(t, before, missingCounts60(t, x))
	require.Zero(t, x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(job.PersonID), hcmperprofile.FieldCodeIn("PHONE", "ID")).CountX(x.ctx))
	require.Equal(t, blocked, x.db.Client.HcmPerProfile.GetX(x.ctx, blocked).Version)
}

// insertBlockedCard60 在提交后写入一条尚未失效但版本号冲突的卡现值，安装到补卡时失败。
func insertBlockedCard60(t *testing.T, x *formal0037, person int64) int64 {
	t.Helper()
	name := x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.FieldCode("NAME"),
		hcmperprofile.ActiveUntilIsNil()).OnlyX(x.ctx)
	until := time.Now().Add(365 * 24 * time.Hour)
	return x.db.Client.HcmPerProfile.Create().SetTenantID(1).SetPersonID(person).SetFieldCode("CARD").SetEdition(50).
		SetSecretID(ptrVal60(name.SecretID)).SetNillableRevisionID(name.RevisionID).SetCommandID(name.CommandID).
		SetActiveFrom(name.ActiveFrom).SetActiveUntil(until).SaveX(x.ctx).Version
}

// prepareMissing60 先经正式入口建完整旧档，再只移除指定资料模拟历史缺项。
func prepareMissing60(t *testing.T, fields ...string) (*formal0037, *ent.HcmPerEmployment) {
	t.Helper()
	x := startFormal0037(t)
	job := openFirst60(t, x)
	removeProfiles60(t, x, job.PersonID, fields...)
	return x, job
}

// removeProfiles60 只清掉旧档现值行及其密文用途，原姓名或其他有值字段保留。
func removeProfiles60(t *testing.T, x *formal0037, person int64, fields ...string) {
	t.Helper()
	rows := x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.ActiveUntilIsNil(),
		hcmperprofile.FieldCodeIn(fields...)).AllX(x.ctx)
	for _, row := range rows {
		removeProfileRow60(t, x, row)
	}
}

// removeProfileRow60 依次删除该现值的用途、现值行和密文，避免留下悬空引用。
func removeProfileRow60(t *testing.T, x *formal0037, row *ent.HcmPerProfile) {
	t.Helper()
	x.db.Client.HcmPerRetention.Delete().Where(hcmperretention.ProfileID(row.ID)).ExecX(x.ctx)
	secret := int64(0)
	if row.SecretID != nil {
		secret = *row.SecretID
		x.db.Client.HcmPerRetention.Delete().Where(hcmperretention.SecretID(secret)).ExecX(x.ctx)
	}
	// 外键要求先删现值行，再删不被引用的密文。
	x.db.Client.HcmPerProfile.DeleteOneID(row.ID).ExecX(x.ctx)
	if secret > 0 {
		x.db.Client.HcmPerSecret.DeleteOneID(secret).ExecX(x.ctx)
	}
}

// legacyTx60 把旧档工作、主岗、号主和工号放在同一事务，延迟主职校验才能通过。
type legacyTx60 struct {
	t  *testing.T
	x  *formal0037
	tx *ent.Tx
}

// legacyCo2Work60 用既有在职员工生成另一公司旧工作，故意不含待遇以验证补缺。
func legacyCo2Work60(t *testing.T, x *formal0037, co1 *ent.HcmPerEmployment) (*ent.HcmPerEmployment, []string) {
	t.Helper()
	// 先发布第二家公司岗位、工资组和启用规则。
	x.secondCompany0037(t)
	x.secondPolicy0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co2", "enabledFrom": x.day})
	// 模板也按该公司业务键单独签认。
	x.secondPolicy0037(t, "TEMPLATE", "HISTORY", object{"columns": openingHeader60(t), "checkVersion": 1, "signature": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"})
	// 工作、主岗、号主和用途同事务建立，延迟主职校验才成立。
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	l := legacyTx60{t: t, x: x, tx: tx}
	person := tx.HcmPerPerson.GetX(x.ctx, co1.PersonID)
	job := l.job(co1, person)
	seg := l.segment(co1, job)
	owner := l.owner(job, person)
	ident := l.identifier(co1, job)
	l.uses(job, owner, ident)
	require.NoError(t, tx.Commit())
	return job, append(jobRows60(x, []*ent.HcmPerEmployment{job}), co2Core60(t, x, job, seg)...)
}

// job 新建另一公司旧雇佣，不在当前启用的补缺入口路径内。
func (l legacyTx60) job(co1 *ent.HcmPerEmployment, person *ent.HcmPerPerson) *ent.HcmPerEmployment {
	l.t.Helper()
	from, hired := co1.ValidFrom, co1.HiredOn
	return l.tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(co1.OriginBookID).SetRevisionID(co1.RevisionID).
		SetPersonID(person.ID).SetEmploymentNo("legacy-co2").SetEmployerKey("co2").SetRelationKind(co1.RelationKind).
		SetRelationProof("legacy-co2").SetLastEventID(co1.LastEventID).SetValidFrom(from).SetNillableHiredOn(hired).SaveX(l.x.ctx)
}

// segment 复制原主岗结构到另一公司，仍用本店岗位与工资组，不写待遇。
func (l legacyTx60) segment(co1 *ent.HcmPerEmployment, job *ent.HcmPerEmployment) *ent.HcmPerSegment {
	l.t.Helper()
	src := l.tx.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(co1.ID)).OnlyX(l.x.ctx)
	return l.tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(src.OriginBookID).SetRevisionID(job.RevisionID).
		SetEmploymentID(job.ID).SetValidFrom(src.ValidFrom).SetKind("PRIMARY").SetSegmentNo("legacy-co2-1").SetOrgID(src.OrgID).
		SetWorksiteKey(src.WorksiteKey).SetSiteZone(src.SiteZone).SetPositionKey("post2").SetShareKey("legacy-co2").SetFte("1").
		SetQuotaKey("quota2").SetOccupancyKey("legacy-co2").SetPayGroup("pay2").SetPayorKey("co2").SetCurrency("CNY").
		SetProofRef("legacy-co2").SaveX(l.x.ctx)
}

// owner 建立另一公司原号主，供原号定位与号史核对。
func (l legacyTx60) owner(job *ent.HcmPerEmployment, person *ent.HcmPerPerson) *ent.HcmPerStaffOwner {
	l.t.Helper()
	return l.tx.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey("co2").SetStaffNo("0009").
		SetSubjectKey(person.PersonKey).SetProofKey("legacy-co2").SetRevisionID(job.RevisionID).SaveX(l.x.ctx)
}

// identifier 建立另一公司工号标识，复制原结构的必填版本字段。
func (l legacyTx60) identifier(co1 *ent.HcmPerEmployment, job *ent.HcmPerEmployment) *ent.HcmPerIdentifier {
	l.t.Helper()
	src := l.tx.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co1"), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.PersonID(job.PersonID)).OnlyX(l.x.ctx)
	return l.tx.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(src.OriginBookID).SetRevisionID(job.RevisionID).
		SetKind("STAFF").SetNamespace("co2").SetValueKey("0009").SetPersonID(job.PersonID).SetSourceKey(src.SourceKey).
		SetProofRef(src.ProofRef).SetValidFrom(src.ValidFrom).SaveX(l.x.ctx)
}

// uses 只建号主与工作的两种用途，触发器和号史仍需真实成立。
func (l legacyTx60) uses(job *ent.HcmPerEmployment, owner *ent.HcmPerStaffOwner, ident *ent.HcmPerIdentifier) {
	l.t.Helper()
	src := l.tx.HcmPerStaffUse.Query().Where(hcmperstaffuse.CompanyKey("co1"), hcmperstaffuse.Role("COMPANY")).OnlyX(l.x.ctx)
	for _, role := range []string{"COMPANY", "WORK"} {
		b := l.tx.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(src.OriginBookID).SetCompanyKey("co2").
			SetRole(role).SetPersonID(job.PersonID).SetOwnerID(owner.ID).SetRevisionID(job.RevisionID).SetValidFrom(src.ValidFrom)
		if role == "WORK" {
			b.SetIdentifierID(ident.ID).SetEmploymentID(job.ID)
		}
		b.SaveX(l.x.ctx)
	}
}

// co2Rows60 只投影另一公司旧工作和号主、标识，补待遇不得改写它们。
func co2Rows60(t *testing.T, x *formal0037, job *ent.HcmPerEmployment) []string {
	t.Helper()
	seg := x.db.Client.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(job.ID)).OnlyX(x.ctx)
	return append(jobRows60(x, []*ent.HcmPerEmployment{job}), co2Core60(t, x, job, seg)...)
}

// co2Core60 汇总另一公司主岗、号主和工号标识的稳定投影。
func co2Core60(t *testing.T, x *formal0037, job *ent.HcmPerEmployment, seg *ent.HcmPerSegment) []string {
	t.Helper()
	owner := x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co2")).OnlyX(x.ctx)
	ident := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co2")).OnlyX(x.ctx)
	out := segmentRows60(x, []int64{job.ID})
	out = append(out, fmt.Sprintf("%d|%s|%s|%s|%d", owner.ID, owner.CompanyKey, owner.StaffNo, owner.SubjectKey, owner.RevisionID))
	return append(out, fmt.Sprintf("%d|%d|%s|%s|%s|%d", ident.ID, ident.Version, ident.Namespace, ident.ValueKey, ident.Kind, ident.PersonID))
}

// coreRows60 固定原工作、号主和工号标识，缺项补齐不得改写它们。
func coreRows60(t *testing.T, x *formal0037) []string {
	t.Helper()
	jobs := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co1")).AllX(x.ctx)
	out := append(jobRows60(x, jobs), ownerRows60(x)...)
	return append(out, identifierRows60(x)...)
}

// field60 读取指定现值的稳定版号、密文标识和用途截点。
func field60(t *testing.T, x *formal0037, person int64, field string) fieldSnapshot60 {
	t.Helper()
	row := x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.FieldCode(field),
		hcmperprofile.ActiveUntilIsNil()).OnlyX(x.ctx)
	require.NotNil(t, row.SecretID)
	secret := x.db.Client.HcmPerSecret.GetX(x.ctx, *row.SecretID)
	require.NotNil(t, secret.Cipher)
	return fieldSnapshot60{profileID: row.ID, version: row.Version, edition: row.Edition, secretID: secret.ID,
		uid: secret.UID, marker: ptrVal60(secret.Marker), digest: secret.Digest, activeUntil: row.ActiveUntil}
}

// assertFieldRef60 现值密文必须按同一用途还原并与名单值等值。
func (x *formal0037) assertFieldRef60(t *testing.T, person int64, field, want string) {
	t.Helper()
	require.Equal(t, want, x.currentFieldRef60(t, person, field))
}

// currentFieldRef60 验读当前字段密文后计算与名单相同的等值引用。
func (x *formal0037) currentFieldRef60(t *testing.T, person int64, field string) string {
	t.Helper()
	// 现值行和密文必须同属指定人员与字段且仍开放。
	row := x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(person), hcmperprofile.FieldCode(field),
		hcmperprofile.ActiveUntilIsNil()).OnlyX(x.ctx)
	secret := x.db.Client.HcmPerSecret.Query().Where(hcmpersecret.ID(*row.SecretID), hcmpersecret.Item(field),
		hcmpersecret.EraseState("OPEN"), hcmpersecret.PurgedAtIsNil()).OnlyX(x.ctx)
	// 验读明文后按字段类别生成引用，返回前清除。
	plain := x.openFieldPlain60(t, secret)
	defer clear(plain)
	return x.fieldRefFromPlain60(t, secret, plain)
}

// openFieldPlain60 以受控资料库回读当前字段密文。
func (x *formal0037) openFieldPlain60(t *testing.T, secret *ent.HcmPerSecret) []byte {
	t.Helper()
	ref := per.SecretRef{Tenant: secret.TenantID, UID: secret.UID, Version: secret.KeyVersion, Item: secret.Item}
	plain, err := x.keys.Reader(secret.TenantID, secret.Item, secret.KeyVersion).Open(ref, *secret.Cipher)
	require.NoError(t, err)
	return plain
}

// fieldRefFromPlain60 证件只取匹配标记，其余字段复用名单等值引用。
func (x *formal0037) fieldRefFromPlain60(t *testing.T, secret *ent.HcmPerSecret, plain []byte) string {
	t.Helper()
	// 证件引用直接取密文上登记的匹配标记。
	if secret.Item == "ID" {
		return ptrVal60(secret.Marker)
	}
	// 银行卡按开户行和卡号规范化后计算引用。
	if secret.Item == "CARD" {
		var card struct{ Name, Number string }
		require.NoError(t, json.Unmarshal(plain, &card))
		out, err := data.OpeningCardRef(x.store.Keys, card.Name, card.Number)
		require.NoError(t, err)
		return out
	}
	out, err := data.OpeningProfileRef(x.store.Keys, secret.Item, plain)
	require.NoError(t, err)
	return out
}

// phoneRef60 名单手机号的等值引用。
func phoneRef60(t *testing.T, x *formal0037) string {
	t.Helper()
	ref, err := data.OpeningProfileRef(x.store.Keys, "PHONE", []byte("13800000001"))
	require.NoError(t, err)
	return ref
}

// markerRef60 名单证件号的受控匹配标记。
func markerRef60(t *testing.T, x *formal0037) string {
	t.Helper()
	ref, err := x.store.Keys.DocumentMarker("OTHER", []byte("00ZK007"))
	require.NoError(t, err)
	return ref
}

// cardRef60 名单开户行与卡号的等值引用。
func cardRef60(t *testing.T, x *formal0037) string {
	t.Helper()
	ref, err := data.OpeningCardRef(x.store.Keys, "合成银行", "000000000001")
	require.NoError(t, err)
	return ref
}

// assertFilledUses60 新补字段为每份有效工作建立独立现值用途。
func assertFilledUses60(t *testing.T, x *formal0037, job *ent.HcmPerEmployment, fields []string) {
	t.Helper()
	for _, field := range fields {
		// 每个字段只关联本次补入的现值行。
		profile := x.db.Client.HcmPerProfile.Query().Where(hcmperprofile.PersonID(job.PersonID), hcmperprofile.FieldCode(field),
			hcmperprofile.ActiveUntilIsNil()).OnlyX(x.ctx)
		uses := x.db.Client.HcmPerRetention.Query().Where(hcmperretention.ProfileID(profile.ID), hcmperretention.State("OPEN")).AllX(x.ctx)
		require.Len(t, uses, 1)
		require.Equal(t, job.ID, ptrVal60(uses[0].EmploymentID))
		require.Equal(t, fmt.Sprintf("profile:%d:%s", job.ID, field), uses[0].ScopeKey)
		require.Equal(t, "co1", ptrVal60(uses[0].CompanyKey))
	}
}

// assertFilledPay60 缺薪工作补出当前政策的首版待遇、金额密文和期限轴。
func assertFilledPay60(t *testing.T, x *formal0037, job *ent.HcmPerEmployment, amount string) {
	t.Helper()
	pay := x.db.Client.HcmPerPay.Query().Where(hcmperpay.EmploymentID(job.ID)).OnlyX(x.ctx)
	require.Equal(t, "pay2", pay.PayGroup)
	require.Equal(t, "CNY", pay.Currency)
	require.Equal(t, "MONTH", pay.UnitKey)
	require.Equal(t, x.day, pay.ValidFrom.Format(time.DateOnly))
	secret := x.db.Client.HcmPerSecret.GetX(x.ctx, pay.AmountID)
	require.Equal(t, "SALARY", secret.Item)
	ref := per.SecretRef{Tenant: secret.TenantID, UID: secret.UID, Version: secret.KeyVersion, Item: secret.Item}
	plain, err := x.keys.Reader(secret.TenantID, secret.Item, secret.KeyVersion).Open(ref, *secret.Cipher)
	require.NoError(t, err)
	defer clear(plain)
	require.Equal(t, amount, string(plain))
	terms := x.db.Client.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job.ID), hcmperterm.ValidFrom(pay.ValidFrom)).AllX(x.ctx)
	// 只新增工资依据轴，已有原关系轴不重复。
	require.Equal(t, 1, countAxis60(terms, "RELATION"))
	require.Equal(t, 1, countAxisValue60(terms, "PAY_BASIS", fmt.Sprint(pay.ID)))
}

// countAxis60 统计指定期限轴条数。
func countAxis60(rows []*ent.HcmPerTerm, axis string) int {
	n := 0
	for _, row := range rows {
		if row.Axis == axis {
			n++
		}
	}
	return n
}

// countAxisValue60 统计指定期限轴中引用该待遇版的条数。
func countAxisValue60(rows []*ent.HcmPerTerm, axis, value string) int {
	n := 0
	for _, row := range rows {
		if row.Axis == axis && row.ValueKey == value {
			n++
		}
	}
	return n
}

// missingCounts60 统计补缺失败后不得新增的现值、密文、用途、待遇和期限行。
func missingCounts60(t *testing.T, x *formal0037) []int {
	t.Helper()
	return []int{
		x.db.Client.HcmPerProfile.Query().CountX(x.ctx),
		x.db.Client.HcmPerSecret.Query().CountX(x.ctx),
		x.db.Client.HcmPerRetention.Query().CountX(x.ctx),
		x.db.Client.HcmPerPay.Query().CountX(x.ctx),
		x.db.Client.HcmPerTerm.Query().CountX(x.ctx),
	}
}

// missingRow60 用不同真实入职日避开原首次上传内容，只补旧档缺项。
func missingRow60() []string {
	return openingRow60(openingSpec60{"0008", "co1", "post1", "6800.00", "2020-01-03"})
}
