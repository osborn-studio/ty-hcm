// 两位已对上本人的系统管理员和一家有在册员工的门店，供账号与档案对应的各项用例共用。全部是合成数据。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// linkPath 对应申请的接口前缀，清单本身不带后缀。
const linkPath = "enterprise-users/links"

// linkEnv 提交人和核对人是两个不同的自然人，都有一店的花名册。
type linkEnv struct {
	*fixture              // 首任管理员，默认作提交人
	second   *fixture     // 第二位管理员，默认作核对人
	ids      [2]uint32    // 两位管理员的账号编号
	rosters  [2]object    // 两位管理员的花名册授权回执
	book     *ent.HcmBook // 唯一的账套
}

// linkStaff 一名合成员工，天数相对业务当天计算。
type linkStaff struct {
	name  string // 姓名
	no    string // 工号
	key   string // 人员标识，空值按工号生成
	store int64  // 门店编号
	from  int    // 入职日
	until *int   // 首个不在册日，空值表示在职
}

// newLinkEnv 先开通两位管理员，再建门店和花名册范围。
func newLinkEnv(t *testing.T) *linkEnv {
	t.Helper()
	return newLinkEnvWith(t, linkItems)
}

// newLinkEnvWith 授权目录可以调整，其余与通常的准备相同。
func newLinkEnvWith(t *testing.T, items func([]object) []object) *linkEnv {
	t.Helper()
	f := personnelFixture(t, items)
	e := &linkEnv{fixture: f, book: f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))}
	catalog(t, f, "link")
	e.firstAdmin(t)
	e.secondAdmin(t)
	e.company(t)
	// 每位管理员的花名册范围由另一位授予，不能自己给自己。
	e.rosters[1] = perDirect(t, f, float64(e.ids[1]), "roster")
	e.rosters[0] = perDirect(t, e.second, float64(e.ids[0]), "roster")
	return e
}

// linkItems 两家门店用平台编号，花名册可看姓名、工号、门店和岗位原文。
func linkItems(items []object) []object {
	stores := items[0]["objects"].([]object)
	stores[0]["key"], stores[1]["key"] = "4001", "4002"
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		for _, key := range []string{"name", "store", "position", "company"} {
			fields[key] = []string{"read"}
		}
	}
	return items
}

// editCatalog 在当前授权目录上修改一处后重新发布，其余项目保持原样。
func editCatalog(t *testing.T, change func(object)) {
	t.Helper()
	const key = "PLAT_SCOPE_CATALOG_FILE"
	raw, err := os.ReadFile(os.Getenv(key))
	require.NoError(t, err)
	var rows []object
	require.NoError(t, json.Unmarshal(raw, &rows))
	change(rows[0])
	raw, err = json.Marshal(rows)
	require.NoError(t, err)
	// 每次发布都用新的隔离文件。
	file := filepath.Join(t.TempDir(), "scopes.json")
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	t.Setenv(key, file)
}

// registerManager 由部署端登记一位管理员的账号和人员。
func registerManager(t *testing.T, user uint32, person string) {
	t.Helper()
	editCatalog(t, func(c object) {
		c["managers"] = append(c["managers"].([]any), object{"userId": user, "personKey": person})
	})
}

// firstAdmin 首任管理员按原有的首次关联对上本人。
func (e *linkEnv) firstAdmin(t *testing.T) {
	t.Helper()
	editCatalog(t, func(c object) { c["managers"].([]any)[0].(object)["personKey"] = "m1" })
	row := detail(t, e.fixture, e.call(t, "me", nil, 200))
	e.ids[0] = uint32(row["id"].(float64))
	in := actionInput(row, "BIND")
	in["personKey"] = "m1"
	e.call(t, changePath, confirmInput(t, e.fixture, in), 200)
	e.token = e.call(t, "login", e.login, 200)["access_token"].(string)
}

// secondAdmin 第二位管理员先开户并在授权目录登记，再对上本人、增设为管理员。
func (e *linkEnv) secondAdmin(t *testing.T) {
	t.Helper()
	id, login := e.account(t, "second_admin", "第二管理员")
	e.ids[1] = id
	registerManager(t, id, "m2")
	in := editExisting(t, e.fixture, float64(id))
	in["identityAction"], in["personKey"] = "BIND", "m2"
	e.call(t, editorPath+"/preview", in, 200)
	e.call(t, editorPath+"/apply", in, 200)
	in = editExisting(t, e.fixture, float64(id))
	in["administrator"] = object{"action": "ADD", "until": managerState(t, e.fixture, 0)["gapAt"]}
	e.call(t, editorPath+"/preview", in, 200)
	e.call(t, editorPath+"/apply", in, 200)
	e.second = directLogin(t, e.fixture, login)
}

// account 用新建用户接口开一个没有对上人的账号，返回编号和登录凭据。
func (e *linkEnv) account(t *testing.T, username, realname string) (uint32, object) {
	t.Helper()
	secret := newAccountInput(t, e.fixture)["password"]
	data := object{"username": username, "realname": realname, "password": secret, "status": "NORMAL"}
	row := e.call(t, "users", object{"data": data, "requestKey": rand.Text()}, 200)
	return uint32(row["id"].(float64)), object{"username": username, "password": secret, "grant_type": "password"}
}

// company 建两家门店、岗位、组织版本、公司资料版和主核算范围。
func (e *linkEnv) company(t *testing.T) {
	t.Helper()
	e.store(t, 4001, "一店")
	// 组织版本和公司资料版沿用人事用例的同一份建法，它只认 4001 是门店。
	a := &approvalEnv{matchEnv: &matchEnv{fixture: e.fixture, book: e.book}}
	start := onboardTree(t, a)
	seedMatrix12(t, a, "co1")
	e.store(t, 4002, "二店")
	db, ctx := e.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.OrgUnit.GetX(ctx, 4002).ParentID
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4002).SetParentID(int64(*parent)).SetKind("STORE").SetName("二店").SetCode("S2").SetStatus("ON").
		SetApprovalID("org-S2").SetEvidence("组织版本核准").SetActorID(1).SetValidFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).
		SetEffectiveAt(start).SetAppliedAt(start).ExecX(ctx)
	// 两家店都归本账套管人事，并由同一家公司审批。
	for _, id := range []int64{4001, 4002} {
		db.HcmBookOrg.Create().SetTenantID(1).SetBookID(e.book.ID).SetOrgID(id).SetPurpose("PRIMARY").SetBusiness("HR").
			SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
		a.policy(t, "APPROVAL", fmt.Sprint("store-", id), object{"bookId": fmt.Sprint(e.book.ID), "store": fmt.Sprint(id), "company": "co1"})
	}
}

// store 建一家门店和它的店员岗位。
func (e *linkEnv) store(t *testing.T, id uint32, name string) {
	t.Helper()
	db, ctx := e.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	code := fmt.Sprint("S", id-4000)
	db.OrgUnit.Create().SetID(id).SetTenantID(1).SetParentID(parent).SetCode(code).SetName(name).SetType("DIVISION").ExecX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(id).SetCode("post" + code).SetName(name + "店员").SetStatus("ON").ExecX(ctx)
}

// hire 在一个事务内写入花名册需要的全部事实，返回档案编号。
func (e *linkEnv) hire(t *testing.T, s linkStaff) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := e.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	rev := e.origin(t, tx, s.no)
	from := workDay(t, s.from)
	if s.key == "" {
		s.key = "secret-person-" + s.no
	}
	p := tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonKey(s.key).
		SetPersonNo("secret-number-" + s.no).SetDisplayName(s.name).SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonID(p.ID).
		SetEmploymentNo("job-" + s.no).SetEmployerKey("co1").SetRelationKind("FULL").SetRelationProof("proof-" + s.no).
		SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).SetValidFrom(from).SetHiredOn(from)
	// 已离职的雇佣必须带离职原单。
	if s.until != nil {
		job.SetValidUntil(workDay(t, *s.until)).SetExitRef("exit-" + s.no)
	}
	e.place(t, tx, job.SaveX(ctx), s)
	tx.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonID(p.ID).SetKind("STAFF").
		SetNamespace("co1").SetSourceKey("staff").SetValueKey(s.no).SetProofRef("proof").SetValidFrom(from).ExecX(ctx)
	require.NoError(t, tx.Commit())
	return p.ID
}

// place 写主岗、在职状态和生效凭据，三者与雇佣同起止。
func (e *linkEnv) place(t *testing.T, tx *ent.Tx, job *ent.HcmPerEmployment, s linkStaff) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	key := "seg-" + s.no
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetNillableValidUntil(job.ValidUntil).SetKind("PRIMARY").SetSegmentNo(key).SetOrgID(s.store).
		SetWorksiteKey("site").SetSiteZone("Asia/Shanghai").SetPositionKey(fmt.Sprint("postS", s.store-4000)).SetShareKey(key).SetFte("1").
		SetQuotaKey(key).SetOccupancyKey(key).SetPayGroup("pay1").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("approved").ExecX(ctx)
	tx.HcmPerTerm.Create().SetTenantID(1).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).SetEmploymentID(job.ID).SetAxis("STATUS").
		SetValueKey("REGULAR").SetProofRef("proof").SetValidFrom(job.ValidFrom).SetNillableValidUntil(job.ValidUntil).ExecX(ctx)
	e.adopt(t, tx, tx.HcmRevision.GetX(ctx, job.RevisionID))
}

// adopt 补齐来源登记、执行回执和生效结果，没有生效凭据的任职不进花名册。
func (e *linkEnv) adopt(t *testing.T, tx *ent.Tx, rev *ent.HcmRevision) {
	t.Helper()
	ctx, now, digest := viewer.NewSystemViewerContext(t.Context()), time.Now().UTC(), strings.Repeat("c", 64)
	key := fmt.Sprint("entry-", rev.ID)
	run := tx.HcmExecution.Create().SetTenantID(1).SetBookID(rev.BookID).SetRevisionID(rev.ID).SetInitiatorBindingID(rev.OwnerBindingID).
		SetOwnerMemberID(rev.OwnerMemberID).SetInstructionKey(key).SetExecutorKey("local").SetHandlerCode("PER_ENTRY").SetEffectKey(key).
		SetInputDigest(digest).SetDueAt(now).SetState("APPLIED").SetFinishedAt(now).SetReceiptKey(key).SetResultRef(key).SaveX(ctx)
	claim := tx.HcmPerClaim.Create().SetTenantID(1).SetBookID(rev.BookID).SetRevisionID(rev.ID).SetSourceSystem("TEST").SetSourceKind("ENTRY").
		SetSourceKey(key).SetSourceVersion("1").SetDigest(digest).SetState("OPEN").SaveX(ctx)
	// 来源只能从在办登记开始，再改为已采用。
	claim.Update().SetState("APPLIED").SetClosedAt(now).AddVersion(1).ExecX(ctx)
	tx.HcmPerEffect.Create().SetTenantID(1).SetBookID(rev.BookID).SetRevisionID(rev.ID).SetSourceSystem("TEST").SetSourceKind("ENTRY").
		SetSourceKey(key).SetSourceVersion("1").SetDigest(digest).SetExecutionID(run.ID).SetResultRef(key).SetAppliedAt(now).ExecX(ctx)
}

// origin 每名员工各有一份人事原单，经办人是首任管理员。
func (e *linkEnv) origin(t *testing.T, tx *ent.Tx, key string) *ent.HcmRevision {
	t.Helper()
	c := &holdCase{allocationCase: allocationCase{fixture: e.fixture}, user: e.ids[0]}
	return c.origin(t, tx, key)
}

// bindings 一个账号从早到晚的全部关联。
func (e *linkEnv) bindings(t *testing.T, user uint32) []*ent.HcmPersonBinding {
	t.Helper()
	return e.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(user))).Order(ent.Asc(hcmpersonbinding.FieldID)).
		AllX(viewer.NewSystemViewerContext(t.Context()))
}

// staffKey 一份档案的人员标识，只用来核对写入结果和检查有没有外泄。
func (e *linkEnv) staffKey(t *testing.T, id int64) string {
	t.Helper()
	return e.db.Client.HcmPerPerson.GetX(viewer.NewSystemViewerContext(t.Context()), id).PersonKey
}
