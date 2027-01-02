// 本人资料用例的合成企业：三家公司各一本账，账号走真实登录，人员和任职全部为虚构数据。
package directory

import (
	"context"
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	platformcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// selfWorld0003 一个企业的登录态和资料，日期都按当天零点推算。
type selfWorld0003 struct {
	t    *testing.T
	ctx  context.Context
	db   *ent.Client
	auth *identity.Manager
	key  string    // 平台登录加密用的合成密钥
	day  time.Time // 当天的 UTC 零点
}

// selfBooks0003 三家合成公司各自的账套编号。
var selfBooks0003 = []int64{8, 9, 10}

// newSelfWorld0003 建好企业、账套、组织和岗位名称，人员由各用例自己添加。
func newSelfWorld0003(t *testing.T) *selfWorld0003 {
	t.Helper()
	ctx, db, _ := endTestDB(t)
	key, err := platformcrypto.GenerateAESKey(32)
	endEnsure(t, err)
	w := &selfWorld0003{t: t, ctx: ctx, db: db, key: string(key), day: time.Now().UTC().Truncate(24 * time.Hour)}
	w.auth = identity.New(db, w.key)
	db.Tenant.Create().SetID(1).SetName("合成企业").SetCode("self03").SetStatus("ON").ExecX(ctx)
	// 每家公司一本账，编号与公司一一对应。
	for n, id := range selfBooks0003 {
		db.HcmBook.Create().SetID(id).SetTenantID(1).SetCode(fmt.Sprintf("book%d", n)).SetName("合成账套").SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").ExecX(ctx)
		w.unit(int64(1+n), "COMPANY", fmt.Sprintf("co%d", n), fmt.Sprintf("合成公司%d", n))
	}
	w.unit(11, "STORE", "store", "合成门店")
	w.unit(12, "STORE", "later", "未来门店")
	w.unit(21, "DEPARTMENT", "dept", "合成部门")
	db.Position.Create().SetTenantID(1).SetOrgUnitID(11).SetName("接待").SetCode("front").SetStatus("ON").ExecX(ctx)
	return w
}

// unit 组织名称从很早以前生效，不影响日期用例。
func (w *selfWorld0003) unit(id int64, kind, code, name string) {
	from := w.day.AddDate(-5, 0, 0)
	w.db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(id).SetKind(kind).SetBrand("").SetCode(code).SetName(name).SetStatus("ON").
		SetValidFrom(from).SetEffectiveAt(from).SetAppliedAt(from).SetApprovalID(code).SetActorID(1).SetEvidence("合成核准").ExecX(w.ctx)
}

// account 按平台原有方式建账号，人员键为空时不绑定任何人。
func (w *selfWorld0003) account(id uint32, person string) (string, int64) {
	w.t.Helper()
	name := fmt.Sprintf("self%d", id)
	hash, err := password.NewBCryptCrypto(4).Encrypt(name)
	endEnsure(w.t, err)
	w.db.User.Create().SetID(id).SetTenantID(1).SetUsername(name).SetRealname("合成账号").SetStatus("NORMAL").ExecX(w.ctx)
	w.db.HcmAccountEpoch.Create().SetID(int64(id)).SetVersion(1).ExecX(w.ctx)
	w.db.UserCredential.Create().SetUserID(id).SetTenantID(1).SetIdentifier(name).SetCredentialType("PASSWORD_HASH").
		SetIdentityType("USERNAME").SetCredential(hash).SetStatus("ENABLED").ExecX(w.ctx)
	w.db.Membership.Create().SetID(id).SetTenantID(1).SetUserID(id).SetStatus("ACTIVE").SetIsPrimary(true).ExecX(w.ctx)
	// 先绑定再登录，会话从签发起就带着本人绑定。
	var binding int64
	if person != "" {
		binding = w.db.HcmPersonBinding.Create().SetUserID(int64(id)).SetPersonKey(person).SetEvidenceRef("verified").
			SetBoundAt(time.Now().Add(-time.Hour)).SaveX(w.ctx).ID
	}
	return name, binding
}

// login 用真实登录换取访问令牌。
func (w *selfWorld0003) login(name string) string {
	w.t.Helper()
	raw, err := platformcrypto.AesEncrypt([]byte(name), []byte(w.key), []byte(w.key[:16]))
	endEnsure(w.t, err)
	tok, err := w.auth.Login(w.ctx, name, base64.StdEncoding.EncodeToString(raw))
	endEnsure(w.t, err)
	return tok.Access
}

// person 建一份在用档案，编号、人员键和姓名都由用例给出。
func (w *selfWorld0003) person(id int64, key, name string) {
	w.db.HcmPerPerson.Create().SetID(id).SetTenantID(1).SetOriginBookID(8).SetRevisionID(4).SetPersonKey(key).SetPersonNo(key).
		SetDisplayName(name).SetState("ACTIVE").SetNote("合成备注不得返回").SetProofRef("proof").ExecX(w.ctx)
}

// job 在第 n 家公司建一份一年前入职的工作，编号同时用作工号，返回雇佣编号。
func (w *selfWorld0003) job(id, person int64, n int) int64 {
	from, book, company := w.day.AddDate(-1, 0, 0), selfBooks0003[n], fmt.Sprintf("co%d", n)
	w.db.HcmPerEmployment.Create().SetID(id).SetTenantID(1).SetOriginBookID(book).SetRevisionID(4).SetEmploymentNo(fmt.Sprintf("job%d", id)).
		SetPersonID(person).SetEmployerKey(company).SetRelationKind("FULL").SetRelationProof(fmt.Sprintf("proof%d", id)).SetLastEventID(4).
		SetValidFrom(from).SetHiredOn(from.AddDate(0, 0, int(id))).ExecX(w.ctx)
	w.segment(id, book, 11, from)
	w.db.HcmPerTerm.Create().SetTenantID(1).SetOriginBookID(book).SetRevisionID(4).SetEmploymentID(id).SetAxis("STATUS").
		SetValueKey("REGULAR").SetProofRef("proof").SetValidFrom(from).ExecX(w.ctx)
	// 工号归属与使用期分开保存，只给这一份工作使用。
	owner := w.db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey(company).SetStaffNo(fmt.Sprintf("NO%d", id)).
		SetSubjectKey("synthetic").SetRevisionID(4).SetProofKey("proof").SaveX(w.ctx).ID
	w.db.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(book).SetRevisionID(4).SetEmploymentID(id).SetCompanyKey(company).
		SetPersonID(person).SetOwnerID(owner).SetRole("WORK").SetValidFrom(from).ExecX(w.ctx)
	return id
}

// segment 建一段主岗，工资组等敏感列填入可识别的假值，用来确认没有被读出。
func (w *selfWorld0003) segment(job, book, store int64, from time.Time) *ent.HcmPerSegment {
	return w.db.HcmPerSegment.Create().SetTenantID(1).SetValidFrom(from).SetOriginBookID(book).SetRevisionID(4).
		SetSegmentNo(fmt.Sprintf("seg%d-%d", job, store)).SetEmploymentID(job).SetKind("PRIMARY").SetOrgID(store).SetDepartmentID(21).
		SetWorksiteKey("shop").SetSiteZone("Asia/Shanghai").SetPositionKey("front").SetShareKey("share").SetFte("1").SetQuotaKey("quota").
		SetOccupancyKey("unit").SetPayGroup("敏感工资组").SetPayorKey("敏感发薪").SetCurrency("CNY").SetProofRef("proof").SetSeatExempt(false).SaveX(w.ctx)
}

// read 以指定账号登录后读取本人资料，出错即终止用例。
func (w *selfWorld0003) read(token string) MyProfile {
	w.t.Helper()
	got, err := ReadMyProfile(w.ctx, w.auth, token)
	endEnsure(w.t, err)
	return got
}

// worker 一个已绑定并有一份在职工作的员工，返回登录令牌。
func (w *selfWorld0003) worker(id int64, n int) string {
	w.t.Helper()
	key := fmt.Sprintf("person%d", id)
	w.person(id, key, fmt.Sprintf("合成员工%d", id))
	w.job(id, id, n)
	name, _ := w.account(uint32(id), key)
	return w.login(name)
}
