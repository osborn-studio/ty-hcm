// 仅由 run.sh 的 Go 测试覆盖层加载。复用隔离企业和正式人员 HTTP 装配。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	credential "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestPersonnelBrowser 只在脚本新建的本机测试库创建一次性企业。
func TestPersonnelBrowser(t *testing.T) {
	root := os.Getenv("PER_RUN")
	if root == "" || !strings.HasSuffix(os.Getenv("PLAT_TEST_DSN"), "@127.0.0.1:"+os.Getenv("PGPORT")+"/plat_test?sslmode=disable") {
		t.Fatal("缺少专用测试库")
	}
	stages := browserStages
	if os.Getenv("PER_OCR_E2E") == "1" {
		stages = recognitionStages
	}
	x := browserSeed(t, stages)
	browserServe(t, x, root)
}

// browserSeed 只生成合成资料，常驻环境在这里备份，不进入临时服务。
func browserSeed(t *testing.T, stages func(*testing.T, *formal0037)) *formal0037 {
	x := browserSetup(t)
	roundStart(t, x)
	roundBeforeIssue(t, x)
	// 单独准备各阶段原单，主线受阻时仍能实测后续页面。
	if !matrixEnabled() && !roundStandalone() {
		stages(t, x)
	}
	// 分支样本另行准备，保留普通样本的原始单号。
	if branchEnabled() {
		branchStages(t, x)
	}
	browserOffices(t, x)
	// 只在第三组环境准备模板。
	if intakeEnabled() {
		browserTemplates(t, x)
	}
	if roundMode() == "supervisor" {
		roundImport(t, x)
	}
	browserAccounts(t, x)
	browserLabels(t, x)
	return x
}

// browserSetup 先准备正式账号、账套、启用员工和执行权限。
func browserSetup(t *testing.T) *formal0037 {
	limit := int64(30)
	// 上级占满唯一名额。不得由其他待审批入职样本占用。
	if roundMode() == "exempt" || roundMode() == "full" {
		limit = 1
	}
	options := formalOptions0037{Extend: browserCatalog, Limit: &limit}
	if intakeEnabled() || branchEnabled() {
		options.Entry = previousEntryDay(t)
	}
	x := startFormalWith0037(t, options)
	browserKeys(t, x)
	e2eService(t, x)
	x.store = x.platform.Materials(1)
	if os.Getenv("PER_LIFECYCLE") == "1" {
		employmentStaff(t, x)
	}
	if branchEnabled() {
		employmentSupervisor(t, x)
	}
	x.manager0037(t)
	perDirect(t, x.fixture, x.account, "checkName")
	// 第三组由办结上次入职的正式流程授予执行资格，办异动和离职时由员工准备流程授予。
	if intakeEnabled() || branchEnabled() {
		browserFormer(t, x)
	} else if os.Getenv("PER_LIFECYCLE") != "1" {
		perDirect(t, x.fixture, x.maker.User.UserID, "execute")
	}
	return x
}

// browserKeys 在正式材料仓储启动前登记本次全部用途。
func browserKeys(t *testing.T, x *formal0037) {
	// 在首份个人资料入库前一次性登记本轮所需的全部随机用途。
	rows := keyRows0034(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER", "EXEMPT_REASON", "SALARY", "DECISION_REASON", "REPORT", "NOTE", "FIELD_REASON")
	// 保留原文件位置供人工环境在测试退出前复制，沿用正式密钥校验。
	path := formalKeyFile0037(t, rows)
	clear(rows)
	t.Setenv("PLAT_PER_KEYS_FILE", path)
	keys, err := data.LoadPersonnelKeys(path)
	ensure(t, err)
	x.keys = keys
}

// browserLabels 给正式测试目录已有的工资组和工作地点补上业务名称，不改授权。
func browserLabels(t *testing.T, x *formal0037) {
	t.Helper()
	catalogs, err := scopecatalog.LoadAll()
	ensure(t, err)
	for i := range catalogs {
		c := &catalogs[i]
		if c.TenantID == 1 && c.BookID == strconv.FormatInt(x.book.ID, 10) {
			c.PayGroups = []scopecatalog.Label{{ID: "pay2", Name: "合成月薪组"}}
			if matrixEnabled() {
				c.PayGroups = append(c.PayGroups, scopecatalog.Label{ID: "pay3", Name: "合成兼职组"}, scopecatalog.Label{ID: "pay4", Name: "二店月薪组"})
			}
			c.Worksites = []scopecatalog.Label{{ID: "S1", Name: "一店"}, {ID: "S2", Name: "二店"}}
		}
	}
	data, err := json.Marshal(catalogs)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "catalog.json")
	ensure(t, os.WriteFile(path, data, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
}

// browserCatalog 每种权限仍需分别核准。
func browserCatalog(rows []object) []object {
	// 复用已核准的离职和导入授权。
	if intakeEnabled() || branchEnabled() {
		// 异动组的离职动作随 employmentCatalog 登记，不能重复添加。
		if os.Getenv("PER_LIFECYCLE") != "1" {
			rows = formalExitCatalog52(rows)
		}
		rows = formalIntake57(rows)
	}
	// 只发布批量登记目录，不启用受阻模板和原离职工作。
	if roundMode() == "supervisor" {
		rows = formalIntake57(rows)
	}
	rows = detailCatalog5(photoStoreCatalog63(e2eCatalog(rows)))
	if os.Getenv("PER_CHECKS") == "access" {
		checkStoreGrant(rows)
	}
	rows = roundOwnerCatalog(rows)
	rows = cardCatalog27(profilePhoneCatalog26(rows))
	// 人工预览的经办 HR 还能看本单安排和工资，其他组不带这几项。
	if os.Getenv("PER_ENTRY_TERMS") == "1" {
		rows = pageCatalog3(rows)
	}
	if os.Getenv("PER_LIFECYCLE") == "1" {
		return employmentCatalog(rows)
	}
	return pairCatalog29(moveCatalog7(rows))
}

// checkStoreGrant 对照正式门店权限测试，平台可读且公司授权时才能看到工资。
func checkStoreGrant(rows []object) {
	for _, row := range rows {
		if row["action"] == "storeView" {
			fields := row["profile"].(object)["fields"].(object)
			fields["salary"] = []string{"read"}
		}
	}
}

// browserOffices 两家合成雇主及门店使用各自核准的组织、岗位和名额。
func browserOffices(t *testing.T, x *formal0037) {
	pairOffice29(t, x)
	a := employmentOffice(t, x)
	db, ctx := x.db.Client, x.ctx
	db.HcmOrgVersion.Update().Where(org.OrgID(4051)).SetName("合成甲公司").ExecX(ctx)
	db.HcmOrgVersion.Update().Where(org.OrgID(4052)).SetName("合成乙公司").ExecX(ctx)
	db.HcmPerPostVersion.Update().SetReportsTo("post1").ExecX(ctx)
	// 分开授予两店职责，接收人只在二店接收。
	other := reviewAgent28(t, x, "receiver")
	a.grant7(t, other, "storeView", "b")
	a.grant7(t, other, "secondment_receive", "b")
	a.grant7(t, x.reader, "handle", "b")
	profileRule26(t, x)
	if matrixEnabled() {
		matrixDirectory(t, a, other)
	}
}

// browserAccounts 使用随机初始口令替换这次隔离库中指定的合成账号口令。
func browserAccounts(t *testing.T, x *formal0037) {
	for _, action := range []string{"handle", "export", "export_download", "note", "phone_edit", "card_edit"} {
		// 延后组需要核对第三天的名册，由离职分组按完整业务期单独授权。
		if roundNeedsTerm(action) {
			roundGrant(t, x, action)
			continue
		}
		if action == "handle" && exitDelayEnabled() {
			continue
		}
		perDirect(t, x.fixture, x.maker.User.UserID, action)
	}
	second := roundAgent(t, x, "second", "handle", "card_check", "verify")
	roundAgent(t, x, "store", roundStore()...)
	reviewAgent28(t, x, "plain")
	if os.Getenv("PER_LIFECYCLE") == "1" {
		employmentSetup(t, x, second)
	}
	users := []string{"unified_member", "independent_checker", "reviewer_second", "reviewer_store", "reviewer_receiver", "reviewer_plain"}
	// 仅在专用临时库允许已建立的目录管理员登录复核组织和岗位影响。
	if os.Getenv("PER_REPAIR") == "1" {
		users = append(users, "operator")
	}
	// 处置人与发起、审批人分离。
	if intakeEnabled() || branchEnabled() {
		users = append(users, "reviewer_resolver")
	}
	// 返聘全程需本人使用原账号登录，沿用本次隔离库的临时口令。
	if branchEnabled() && os.Getenv("PER_REHIRE_COMPANY") != "" {
		users = append(users, "joiner1")
	}
	// 人工环境另设独立的到岗办理人。
	if intakeEnabled() && os.Getenv("PER_LIFECYCLE") == "1" {
		reviewAgent28(t, x, "arrival", "entry", "execute", "handle")
		users = append(users, "reviewer_arrival")
	}
	users = roundAccounts(t, x, users)
	browserStewards(t, x, second)
	hash, err := x.auth.OnboardPassword(encoded24(t, x.fixture, os.Getenv("PER_PASSWORD")))
	ensure(t, err)
	if x.db.Client.UserCredential.Update().Where(credential.IdentifierIn(users...)).SetCredential(hash).SaveX(x.ctx) != len(users) {
		t.Fatal("验收账号未配齐")
	}
	// 上面给管理员换了口令，原会话随之失效，重新登录后才能发放激活凭据。
	if os.Getenv("PER_REPAIR") == "1" {
		x.token = e2eLogin(t, x.fixture, "operator", os.Getenv("PER_PASSWORD"))
	}
}

// browserStewards 核准管理资格后设置两名负责人。
func browserStewards(t *testing.T, x *formal0037, second *fixture) {
	// 资料权限由管理员指定两位人事负责人。
	registerPerson(t, "admin-verified")
	row := detail(t, x.fixture, x.call(t, "me", nil, 200))
	in := actionInput(row, "BIND")
	in["personKey"] = "admin-verified"
	x.call(t, changePath, confirmInput(t, x.fixture, in), 200)
	x.token = perLoginHTTP(t, x.fixture, x.login).token
	actor, err := x.auth.Resolve(x.ctx, x.token)
	ensure(t, err)
	if !actor.Admin || actor.BookID != x.book.ID {
		t.Fatal("首次绑定后缺少本账套管理资格")
	}
	x.call(t, fieldsPath13+"stewards/read", object{"catalogOnly": true}, 200)
	ids := []uint32{member13(t, x.reader, false), member13(t, second, false)}
	x.call(t, fieldsPath13+"stewards/set", object{"companyKey": "co1", "memberIds": ids, "reason": "联验指定", "requestKey": rand.Text(), "updateMask": "memberIds"}, 200)
}

// browserActivate 只让合成员工通过用户管理发行的一次性凭据设密。
func browserActivate(t *testing.T, x *formal0037, login string) {
	issued := e2eIssueActivation(t, x.fixture, e2ePendingUser(t, x, login))
	q := object{"issueNo": issued["issueNo"], "token": issued["token"], "requestId": rand.Text()}
	q["password"] = encoded24(t, x.fixture, os.Getenv("PER_PASSWORD"))
	if e2eGuest(x.fixture).call(t, activationConsumePath, q, 200)["used"] != true {
		t.Fatal("待入职账号未完成激活")
	}
}

// browserStages 按正式页面接口发单、申报、核验和送审，保留每个阶段的独立样本。
func browserStages(t *testing.T, x *formal0037) {
	for n, name := range []string{"合成填报员", "合成核验员", "合成审批员", "合成报到员"} {
		if n == 2 && (roundMode() == "exempt" || roundMode() == "full") {
			return
		}
		// 收权组先取消唯一待填单，再检查改权限。名册组用原单补交。
		if mode := os.Getenv("PER_CHECKS"); n > 0 && (mode == "access" || mode == "1") {
			return
		}
		e := browserIssue(t, x, name, n+10)
		// 本人填报提前返回之前也要保存分支原单。
		if branchEnabled() {
			branchCase(t, n, &e)
		}
		if n == 0 {
			ensure(t, os.WriteFile(filepath.Join(os.Getenv("PER_RUN"), "applicant"), []byte(e.login), 0600))
			continue
		}
		// 仅保留本次核验样本的合成专号，供本人补交，随隔离临时目录清理。
		if n == 1 && intakeEnabled() {
			ensure(t, os.WriteFile(filepath.Join(os.TempDir(), "verify-applicant"), []byte(e.login), 0600))
		}
		browserAdvance(t, &e, n, intakeEnabled())
		if n == 3 && roundOwner() {
			roundVisit = approvedVisit(t, &e)
		}
	}
}

// browserIssue 使用正式发单和激活入口，后续操作由本人登录。
func browserIssue(t *testing.T, x *formal0037, name string, n int) e2eCase {
	x.person = (formalApplicant0037{Name: name}).applicant0037(n)
	e := e2eIssue(t, x, e2eMode{mode: "SELF"})
	browserActivate(t, x, e.login)
	e.x, e.token = x, e2eLogin(t, x.fixture, e.login, os.Getenv("PER_PASSWORD"))
	return e
}

// browserAdvance 分别保留核验、审批和到岗样本。
func browserAdvance(t *testing.T, e *e2eCase, n int, blocked bool) {
	x := e.x
	e2eFillSelf(t, e)
	if n == 1 {
		return
	}
	e2eVerifyOriginals(t, e)
	if n == 2 {
		own := e2eDesk(t, x.reader, "mine", e.caseID)
		sent := approvalConfirm(t, x.reader, approvalAction(own, "SUBMIT"))
		// 原审批池无人后才暂停，恢复权限不自动重派。
		if blocked {
			browserSuspend(t, x, sent)
		}
		return
	}
	e2eSubmitAndApprove(t, e)
	// 同一份受阻样本必须已有真实批准件。
	if blocked {
		browserLock(t, e)
	}
}

// browserServe 只监听回环地址，平台临时传输密钥仅经匿名描述符交给 Vite。
func browserServe(t *testing.T, x *formal0037, root string) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", os.Getenv("PLAT_DIRECTORY_PORT")))
	ensure(t, err)
	x.auth.FollowClock(&roundLogin)
	service := http.Server{Handler: x.http, ReadHeaderTimeout: 10 * time.Second}
	defer service.Close()
	done := make(chan error, 1)
	go func() { done <- service.Serve(ln) }()
	pipe := os.NewFile(3, "vite")
	_, err = pipe.WriteString(x.key + "\n")
	ensure(t, err)
	ensure(t, pipe.Close())
	browserWait(t, x, root, done)
}

// browserWait 在测试结束时关闭监听并释放夹具。
func browserWait(t *testing.T, x *formal0037, root string, done <-chan error) {
	recognize := recognitionRounds(t, x, root)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case e := <-done:
			t.Fatal(e)
		case <-ticker.C:
			recognize()
			if browserCommand(t, x, root) {
				return
			}
		}
	}
}

// browserCommand 只响应本次隔离目录的操作，无外部管理路由。
func browserCommand(t *testing.T, x *formal0037, root string) bool {
	if _, err := os.Stat(filepath.Join(root, "stop")); err == nil {
		return true
	}
	if os.Getenv("PER_LIFECYCLE") == "1" {
		employmentClock(t, x, root)
	}
	if branchEnabled() {
		branchCommand(t, x, root)
	}
	if intakeEnabled() && os.Getenv("PER_CHECK_ACCESS") == "1" {
		browserApprovalAccess(t, root)
	}
	if roundMode() != "" {
		roundCommand(t, x, root)
	}
	target := filepath.Join(root, "activate")
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return false
	}
	browserActivate(t, x, "browser_joiner")
	ensure(t, os.Rename(target, filepath.Join(root, "active")))
	return false
}
