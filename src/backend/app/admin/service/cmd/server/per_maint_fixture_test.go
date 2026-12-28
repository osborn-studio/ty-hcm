// 维护命令测试夹具只使用本机隔离测试模式、合成身份和随机临时密钥。
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// maintFixture 是隔离模式内的合成企业、账套和两名不同自然人管理员。
type maintFixture struct {
	db          *localdb.Database // 隔离测试库。
	ctx         context.Context   // 系统视图。
	tenantID    int64             // 企业。
	bookID      int64             // 账套。
	preparer    maintOperator     // 准备人账号。
	preparerPwd string            // 准备人口令，仅留测试内存。
	checker     maintOperator     // 核对人账号。
	checkerPwd  string            // 核对人口令，仅留测试内存。
	preparerID  int64             // 准备人绑定。
	checkerID   int64             // 核对人绑定。
	signKey     string            // 当前测试签发方的 Base64 公钥，仅注入部署环境。
	adminID     uint32            // 准备人平台账号。
	memberID    int64             // 准备人成员。
	commandSet  bool              // 是否已建立合成受理命令。
	personSet   bool              // 是否已建立合成人员。
}

// newMaintFixture 建立全新隔离模式，使用真实平台登录和自然人绑定。
func newMaintFixture(t *testing.T) *maintFixture {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("需要本机 plat_test 隔离库")
	}
	// 隔离库每例独占随机模式，结束时由测试框架回收。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	if err != nil {
		t.Fatal("打开隔离模式失败")
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal("准备隔离结构失败")
	}
	f := &maintFixture{db: db, ctx: ctx}
	// 两名不同自然人管理员分属准备和核对职责。
	f.seedBootstrap(t)
	f.seedChecker(t)
	return f
}

// bootstrapSeed 汇总首管账号、绑定和受保护角色。
type bootstrapSeed struct {
	tx        *ent.Tx         // 唯一安装事务。
	account   localdb.Account // 平台账号与企业成员。
	roleID    uint32          // 受保护管理员角色。
	bindingID int64           // 账号当前自然人绑定。
}

// seedBootstrap 在首管绑定后建立账套，使管理范围固定到真实自然人。
func (f *maintFixture) seedBootstrap(t *testing.T) {
	t.Helper()
	f.preparer = maintOperator{Username: "maintprep", RequestKey: "boot"}
	f.preparerPwd = "maint-prep-" + rand.Text()
	seed := f.openBootstrap(t)
	bookID, err := f.createBook(t, seed)
	if err != nil || seed.tx.Commit() != nil {
		t.Fatal("初始化账套失败")
	}
	f.tenantID, f.adminID, f.memberID = int64(seed.account.TenantID), seed.account.UserID, int64(seed.account.MembershipID)
	f.preparerID, f.bookID = seed.bindingID, bookID
	f.preparer.BookID = bookID
}

// openBootstrap 建立首管账号、受保护角色和人员绑定，尚未提交。
func (f *maintFixture) openBootstrap(t *testing.T) bootstrapSeed {
	t.Helper()
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, err := localdb.AccountInTx(f.ctx, tx, f.preparer.Username, f.preparerPwd)
	if err != nil || roles.EnsurePresetsInTx(f.ctx, tx, a.TenantID) != nil {
		t.Fatal("初始化账号失败")
	}
	binding := tx.HcmPersonBinding.Create().SetUserID(int64(a.UserID)).SetPersonKey("person-prep").
		SetEvidenceRef("synthetic").SetBoundAt(time.Now().UTC().Add(-time.Hour)).SaveX(f.ctx)
	// 先固定自然人绑定，再建立受保护角色分配。
	roleID, err := localdb.BindInTx(f.ctx, tx, a)
	if err != nil {
		t.Fatal("绑定首管角色失败")
	}
	return bootstrapSeed{tx: tx, account: a, roleID: roleID, bindingID: binding.ID}
}

// createBook 通过受控模板建立首管账套，人员范围固定到当前绑定。
func (f *maintFixture) createBook(t *testing.T, seed bootstrapSeed) (int64, error) {
	t.Helper()
	in := adminseed.Input{TenantID: seed.account.TenantID, UserID: seed.account.UserID, MembershipID: seed.account.MembershipID,
		RoleID: seed.roleID, Code: "MAINT", Name: "维护测试账套", TimeZone: "UTC", Evidence: "synthetic-maintenance",
		From: time.Now().UTC().Add(-time.Hour), Until: time.Now().UTC().Add(24 * time.Hour)}
	return adminseed.Create(f.ctx, seed.tx, in)
}

// checkerSeed 汇总另一自然人的账号、成员、绑定和角色。
type checkerSeed struct {
	user    *ent.User             // 平台账号。
	member  *ent.Membership       // 当前唯一成员。
	binding *ent.HcmPersonBinding // 当前自然人绑定。
}

// seedChecker 增加同一企业另一自然人管理员，用于独立核对与退役。
func (f *maintFixture) seedChecker(t *testing.T) {
	t.Helper()
	f.checker = maintOperator{Username: "maintcheck", RequestKey: "check"}
	f.checkerPwd = "maint-check-" + rand.Text()
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	seed := f.createChecker(t, tx)
	f.attachCheckerRole(t, tx, seed)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f.checker.BookID, f.checkerID = f.bookID, seed.binding.ID
}

// createChecker 建立另一平台账号、凭据、成员和不同自然人绑定。
func (f *maintFixture) createChecker(t *testing.T, tx *ent.Tx) checkerSeed {
	t.Helper()
	hash, err := password.NewBCryptCrypto().Encrypt(f.checkerPwd)
	if err != nil {
		t.Fatal("生成临时口令摘要失败")
	}
	user := tx.User.Create().SetTenantID(uint32(f.tenantID)).SetUsername(f.checker.Username).SetRealname("核对人").SaveX(f.ctx)
	tx.UserCredential.Create().SetTenantID(uint32(f.tenantID)).SetUserID(user.ID).SetIdentifier(f.checker.Username).
		SetIsPrimary(true).SetCredential(hash).ExecX(f.ctx)
	tx.HcmAccountEpoch.Create().SetID(int64(user.ID)).ExecX(f.ctx)
	member := tx.Membership.Create().SetTenantID(uint32(f.tenantID)).SetUserID(user.ID).SetIsPrimary(true).SaveX(f.ctx)
	// 另一自然人使用独立人员键，不得与原准备人归并。
	binding := tx.HcmPersonBinding.Create().SetUserID(int64(user.ID)).SetPersonKey("person-check").
		SetEvidenceRef("synthetic").SetBoundAt(time.Now().UTC().Add(-time.Hour)).SaveX(f.ctx)
	return checkerSeed{user: user, member: member, binding: binding}
}

// attachCheckerRole 复用同一受保护角色和管理授权，仅增加第二自然人的分配和范围。
func (f *maintFixture) attachCheckerRole(t *testing.T, tx *ent.Tx, seed checkerSeed) {
	t.Helper()
	adminRole := tx.Role.Query().Where(role.TenantIDEQ(uint32(f.tenantID)), role.CodeEQ("platform:admin")).OnlyX(f.ctx)
	tx.MembershipRole.Create().SetTenantID(uint32(f.tenantID)).SetMembershipID(seed.member.ID).SetRoleID(adminRole.ID).
		SetStatus(membershiprole.StatusActive).SetIsPrimary(true).ExecX(f.ctx)
	grant := tx.HcmGrant.Query().Where(hcmgrant.TenantIDEQ(f.tenantID), hcmgrant.BookID(f.bookID), hcmgrant.RoleID(int64(adminRole.ID))).OnlyX(f.ctx)
	first := tx.HcmMemberScope.Query().Where(hcmmemberscope.TenantIDEQ(f.tenantID), hcmmemberscope.BookID(f.bookID)).
		Order(ent.Asc(hcmmemberscope.FieldID)).FirstX(f.ctx)
	now := time.Now().UTC()
	// 分配必须固定到当前绑定，范围与首管共享同一账套授权。
	assignment := tx.HcmAssignment.Create().SetTenantID(f.tenantID).SetBookID(f.bookID).SetMembershipID(int64(seed.member.ID)).
		SetRoleID(int64(adminRole.ID)).SetAssignedBy(int64(f.adminID)).SetBindingID(seed.binding.ID).SetReason("synthetic-maintenance").
		SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(24 * time.Hour)).SaveX(f.ctx)
	tx.HcmMemberScope.Create().SetTenantID(f.tenantID).SetBookID(f.bookID).SetAssignmentID(assignment.ID).
		SetGrantID(grant.ID).SetRoleID(int64(adminRole.ID)).SetScopeKind(first.ScopeKind).SetScopeKey(first.ScopeKey).
		SetSourceVersion(first.SourceVersion).SetReason("synthetic-maintenance").SetDateFrom(first.DateFrom).SetDateTo(first.DateTo).
		SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(24 * time.Hour)).ExecX(f.ctx)
}

// writeMaintInput 生成私有输入文件并返回路径。
func writeMaintInput(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("编码维护输入失败")
	}
	path := filepath.Join(t.TempDir(), "input.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal("写维护输入失败")
	}
	return path
}

// maintCall 描述一次通过真实管道输入口令的维护调用。
type maintCall struct {
	fn       func(context.Context, *localdb.Database, maintIO) error // 被测命令入口。
	input    any                                                     // 写入私有文件的 JSON 参数。
	password string                                                  // 无回显管道口令。
	env      map[string]string                                       // 命令读取的受控环境。
}

// maintOutcome 保存一路维护命令的输出和错误。
type maintOutcome struct {
	stdout string // 标准输出回执。
	err    error  // 命令错误。
}

// maintEnvOf 生成私有输入文件并拼出各维护命令共用的限定环境表。
func maintEnvOf(t *testing.T, call maintCall) map[string]string {
	t.Helper()
	path := writeMaintInput(t, call.input)
	values := map[string]string{"PLAT_PER_TRIAL_FILE": path, "PLAT_PER_TRANSFER_FILE": path,
		"PLAT_PER_RESEAL_FILE": path, "PLAT_PER_RETIRE_FILE": path}
	for k, v := range call.env {
		values[k] = v
	}
	// 材料根目录同时进入进程环境，与命令读取方式保持一致。
	if dir := values["PLAT_PER_MATERIAL_DIR"]; dir != "" {
		t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	}
	return values
}

// runMaintCommand 通过真实无回显管道输入口令并注入限定环境。
func runMaintCommand(t *testing.T, db *localdb.Database, call maintCall) (string, error) {
	t.Helper()
	outcome := runMaintWorker(t, db, call, maintEnvOf(t, call))
	return outcome.stdout, outcome.err
}

// runMaintWorker 在独立管道和输出缓冲中运行一路维护命令，口令不落在环境或文件。
func runMaintWorker(t *testing.T, db *localdb.Database, call maintCall, values map[string]string) maintOutcome {
	reader, writer, err := os.Pipe()
	if err != nil {
		return maintOutcome{err: err}
	}
	go writeMaintPassword(writer, call.password)
	var out bytes.Buffer
	ioEnv := maintIO{In: reader, Out: &out, Env: func(k string) string { return values[k] }}
	err = call.fn(t.Context(), db, ioEnv)
	_ = reader.Close()
	return maintOutcome{stdout: out.String(), err: err}
}

// writeMaintPassword 向无回显管道写入一行口令后立即关闭。
func writeMaintPassword(writer io.WriteCloser, password string) {
	_, _ = io.WriteString(writer, password+"\n")
	_ = writer.Close()
}

// maintVaultRows 构造同企业同匹配键的多用途、多版本临时密钥登记。
func maintVaultRows(specs ...[2]any) []map[string]any {
	tenant := int64(1)
	var match [32]byte
	_, _ = rand.Read(match[:])
	rows := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		item, _ := spec[0].(string)
		version, _ := spec[1].(int32)
		k := envelope.EnvelopeKeys{Tenant: tenant, Version: version, MatchKey: match}
		_, _ = rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, map[string]any{"Item": item, "Tenant": k.Tenant, "Version": k.Version,
			"SealKey": k.SealKey, "MatchKey": k.MatchKey, "SealCheck": k.SealCheck, "MatchCheck": k.MatchCheck})
	}
	return rows
}

// writeMaintVault 以与正式加载器相同的 Go JSON v2 数组格式写私有密钥文件。
func writeMaintVault(t *testing.T, rows []map[string]any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.json")
	writePrivateBytes(t, path, rows, true)
	return path
}

// writePrivateBytes 写 0600 文件；v2 用于 [32]byte 密钥登记格式。
func writePrivateBytes(t *testing.T, path string, value any, v2 bool) {
	t.Helper()
	var body []byte
	var err error
	// 密钥登记和普通命令输入使用各自正式加载器的序列化格式。
	if v2 {
		body, err = jsonv2.Marshal(value)
	} else {
		body, err = json.Marshal(value)
	}
	if err != nil || os.WriteFile(path, body, 0600) != nil {
		t.Fatal("写测试私有文件失败")
	}
}

// seedCommand 建立真实受理命令，供密文迁出和归档引用。
func (f *maintFixture) seedCommand(t *testing.T, id int64, book int64, outcome string) {
	t.Helper()
	if f.commandSet {
		return
	}
	if outcome == "" {
		outcome = "COMPLETED"
	}
	const q = `INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,request_key,request_digest,trace_id,outcome,result_ref)
 VALUES($1,$2,$3,'u:1:m:1:b:1','PER_ENTRY','maint-case','maint-req',repeat('b',64),'maint-trace',$4,'maint-ref')`
	if _, err := f.db.MaintenanceSQL().ExecContext(f.ctx, q, id, f.tenantID, book, outcome); err != nil {
		t.Fatalf("建立合成命令失败：%v", err)
	}
	f.commandSet = true
}

// draftRef 定位合成草案原单、首版修订及其所属账套。
type draftRef struct {
	book       int64 // 所属账套。
	caseID     int64 // 原单。
	revisionID int64 // 首版修订。
}

// seedDraftRevision 建立文件引用所需的草案修订，不创建业务执行。
func (f *maintFixture) seedDraftRevision(t *testing.T, ref draftRef) {
	t.Helper()
	tx, err := f.db.MaintenanceSQL().BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// 原单与当前修订互引在同一事务提交。
	f.insertDraftCase(t, tx, ref)
	if err = f.insertDraftRevision(t, tx, ref); err != nil {
		t.Fatalf("建立草案修订失败：%v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatalf("提交草案修订失败：%v", err)
	}
}

// insertDraftCase 写入本轮合成原单。
func (f *maintFixture) insertDraftCase(t *testing.T, tx *sql.Tx, ref draftRef) {
	t.Helper()
	const q = `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES($1,$2,$3,'PER',$4,'one')`
	if _, err := tx.ExecContext(f.ctx, q, ref.caseID, f.tenantID, ref.book, "case-"+strconv.FormatInt(ref.caseID, 10)); err != nil {
		t.Fatalf("建立草案原单失败：%v", err)
	}
}

// insertDraftRevision 写入首版草案修订，满足文件引用外键。
func (f *maintFixture) insertDraftRevision(t *testing.T, tx *sql.Tx, ref draftRef) error {
	t.Helper()
	const q = `INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES($1,$2,$3,$4,1,$5,$6,'entry','v1','{}')`
	_, err := tx.ExecContext(f.ctx, q, ref.revisionID, f.tenantID, ref.book, ref.caseID, f.adminID, f.preparerID)
	return err
}

// seedRetiredRole 建立本轮无登录旧写者角色，结束即移除，不触碰他人角色。
func (f *maintFixture) seedRetiredRole(t *testing.T) string {
	t.Helper()
	name := "maint_retired_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := f.db.MaintenanceSQL().ExecContext(f.ctx, `CREATE ROLE "`+name+`" NOLOGIN`); err != nil {
		t.Fatalf("建立合成旧角色失败：%v", err)
	}
	t.Cleanup(func() {
		_, _ = f.db.MaintenanceSQL().ExecContext(context.Background(), `DROP ROLE IF EXISTS "`+name+`"`)
	})
	return name
}

// fence 构造满足当前隔离库和旧写者停用的冻结围栏。
func (f *maintFixture) fence(t *testing.T) fenceInput {
	t.Helper()
	var dbName, schema, user string
	if err := f.db.MaintenanceSQL().QueryRowContext(f.ctx, `SELECT current_database(),current_schema(),session_user`).Scan(&dbName, &schema, &user); err != nil {
		t.Fatal("读取隔离库身份失败")
	}
	return fenceInput{Installer: user, Retired: []string{f.seedRetiredRole(t)}, Version: "0010", Frozen: true, InFlight: 0}
}

// secondBook 在同企业再建一个账套，供跨账套清单用例。
func (f *maintFixture) secondBook(t *testing.T) *ent.HcmBook {
	t.Helper()
	first := f.db.Client.HcmBook.Query().OnlyX(f.ctx)
	book, err := f.db.Client.HcmBook.Create().SetTenantID(f.tenantID).SetCode(first.Code + "2").SetName(first.Name + "二").
		SetStatus(first.Status).SetTimeZone(first.TimeZone).Save(f.ctx)
	if err != nil {
		t.Fatalf("建立第二账套失败：%v", err)
	}
	return book
}

// fileSeed 描述一份合成旧附件及其归属清单。
type fileSeed struct {
	root           string // 私有材料根。
	rowID          int64  // 原文件引用。
	fileID         int64  // 文件登记。
	revisionID     int64  // 原修订。
	slot           string // 人事附件位置。
	raw            []byte // 合成原文。
	bookID         int64  // 来源账套，零值用夹具账套。
	commandOutcome string // 来源指令结果，零值按已完成登记。
}

// sourceBook 返回旧件实际来源账套。
func (seed fileSeed) sourceBook(defaultBook int64) int64 {
	if seed.bookID == 0 {
		return defaultBook
	}
	return seed.bookID
}

// seedFilePiece 在指定私有根建立旧附件、原修订引用和文件登记。
func (f *maintFixture) seedFilePiece(t *testing.T, seed fileSeed) (migrations.PERPiece, string) {
	t.Helper()
	// 原单、修订、人员、指令和文件引用必须同属来源账套，才能满足复合外键和来源核对。
	book := seed.sourceBook(f.bookID)
	f.seedCommand(t, 1, book, seed.commandOutcome)
	ref := draftRef{book: book, caseID: seed.revisionID, revisionID: seed.revisionID}
	f.seedDraftRevision(t, ref)
	f.seedPersonOnce(t, ref)
	digest, key := f.insertSeedFile(t, seed, book)
	piece := migrations.PERPiece{Tenant: f.tenantID, Book: book, Person: 11, Subject: "P1", Company: "A", Kind: "FILE",
		Row: seed.rowID, Field: "ID", Edition: 1, Command: 1, File: seed.fileID, Version: "v1", Digest: digest,
		Proof: "proof-" + strconv.FormatInt(seed.rowID, 10), Due: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	return piece, key
}

// seedPersonOnce 只建立一次合成人员，来源账套和修订取自首件草案。
func (f *maintFixture) seedPersonOnce(t *testing.T, ref draftRef) {
	t.Helper()
	if f.personSet {
		return
	}
	const q = `INSERT INTO hcm_per_person(id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
 VALUES(11,$1,$2,$3,'P1','0007','合成员工','ACTIVE','E1')`
	if _, err := f.db.MaintenanceSQL().ExecContext(f.ctx, q, f.tenantID, ref.book, ref.revisionID); err != nil {
		t.Fatalf("建立合成人员失败：%v", err)
	}
	f.personSet = true
}

// insertSeedFile 写受控旧附件字节、文件登记和原引用，返回内容摘要与随机键。
func (f *maintFixture) insertSeedFile(t *testing.T, seed fileSeed, book int64) (string, string) {
	t.Helper()
	digestBytes := sha256.Sum256(seed.raw)
	digest := hex.EncodeToString(digestBytes[:])
	key := rand.Text()
	if err := os.WriteFile(filepath.Join(seed.root, key), seed.raw, 0600); err != nil {
		t.Fatal("写旧附件失败")
	}
	f.insertFileRef(t, seed, book, digest)
	f.insertFileRow(t, seed, key, digest)
	return digest, key
}

// insertFileRef 按指定来源账套写入人事附件引用与原修订关系。
func (f *maintFixture) insertFileRef(t *testing.T, seed fileSeed, book int64, digest string) {
	t.Helper()
	const fileRef = `INSERT INTO hcm_file_ref(id,tenant_id,book_id,revision_id,slot_key,file_id,file_version,content_digest,coverage)
 VALUES($1,$2,$3,$4,$5,$6,'v1',$7,'{"version":1}')`
	if _, err := f.db.MaintenanceSQL().ExecContext(f.ctx, fileRef, seed.rowID, f.tenantID, book, seed.revisionID, seed.slot, seed.fileID, digest); err != nil {
		t.Fatalf("建立旧附件引用失败：%v", err)
	}
}

// insertFileRow 写入受控本地文件登记。
func (f *maintFixture) insertFileRow(t *testing.T, seed fileSeed, key, digest string) {
	t.Helper()
	const fileRow = `INSERT INTO files(id,tenant_id,provider,file_guid,content_hash,size) VALUES($1,$2,'LOCAL',$3,$4,$5)`
	if _, err := f.db.MaintenanceSQL().ExecContext(f.ctx, fileRow, seed.fileID, f.tenantID, key, digest, len(seed.raw)); err != nil {
		t.Fatalf("建立文件登记失败：%v", err)
	}
}

// conversionInputOf 把既有清单转换为维护文件中的字段，保持签名原文一致。
func (f *maintFixture) conversionInputOf(t *testing.T, piece migrations.PERPiece, fence fenceInput) conversionInput {
	t.Helper()
	var dbName, schema string
	if err := f.db.MaintenanceSQL().QueryRowContext(f.ctx, `SELECT current_database(),current_schema()`).Scan(&dbName, &schema); err != nil {
		t.Fatal("读取隔离库范围失败")
	}
	return conversionInput{Database: dbName, Schema: schema, Expires: time.Now().UTC().Add(time.Minute).Unix(), Fence: fence,
		Piece: pieceInput{Tenant: piece.Tenant, Book: piece.Book, Person: piece.Person, Subject: piece.Subject, Company: piece.Company,
			Kind: piece.Kind, Row: piece.Row, Field: piece.Field, Edition: piece.Edition, Command: piece.Command, File: piece.File,
			Version: piece.Version, Digest: piece.Digest, Proof: piece.Proof, Due: piece.Due.Format(time.RFC3339Nano)}}
}

// signConversion 在测试侧生成独立签发方签章和受控公钥，不写回任何在线配置。
func signConversion(t *testing.T, in conversionInput, private ed25519.PrivateKey) signedConversionInput {
	t.Helper()
	conv, err := in.toConversion()
	if err != nil {
		t.Fatal("构造签名原文失败")
	}
	body, err := json.Marshal(conv)
	if err != nil {
		t.Fatal("编码签名原文失败")
	}
	signature := ed25519.Sign(private, body)
	return signedConversionInput{Conversion: in, Signature: base64.StdEncoding.EncodeToString(signature)}
}

// seededSecrets 是合成旧版密文和两版密钥文件的测试夹具。
type seededSecrets struct {
	keyFile  string              // 含旧版和新版的私有密钥文件。
	oldKeys  *data.PersonnelKeys // 正式加载后的两版密钥簿。
	oldIDs   []int64             // 旧版密文行标识。
	oldPlain []string            // 合成原值，仅用于测试核对，不进日志。
}

// seedOldSecrets 用旧版密钥真实写入库内密文，并准备双读新写密钥文件。
func (f *maintFixture) seedOldSecrets(t *testing.T, item string, count int) seededSecrets {
	t.Helper()
	f.seedCommand(t, 1, f.bookID, "")
	oldKey, newKey := newEnvelopePair(t, f.tenantID, item)
	oldIDs, plains := f.writeOldRows(t, oldKey, item, count)
	keyFile := writeMaintVault(t, envelopeRows(oldKey, newKey, item))
	keys, err := data.LoadPersonnelKeys(keyFile)
	if err != nil {
		t.Fatal("加载两版密钥登记失败")
	}
	return seededSecrets{keyFile: keyFile, oldKeys: keys, oldIDs: oldIDs, oldPlain: plains}
}

// newEnvelopePair 生成同企业、同匹配键、不同密封版本的临时密钥。
func newEnvelopePair(t *testing.T, tenant int64, item string) (envelope.EnvelopeKeys, envelope.EnvelopeKeys) {
	t.Helper()
	var match [32]byte
	_, _ = rand.Read(match[:])
	oldKey := envelope.EnvelopeKeys{Tenant: tenant, Version: 1, MatchKey: match}
	_, _ = rand.Read(oldKey.SealKey[:])
	oldKey.SealCheck, oldKey.MatchCheck = oldKey.Checks()
	newKey := envelope.EnvelopeKeys{Tenant: tenant, Version: 2, MatchKey: match}
	_, _ = rand.Read(newKey.SealKey[:])
	newKey.SealCheck, newKey.MatchCheck = newKey.Checks()
	return oldKey, newKey
}

// envelopeRows 把两版密钥转为正式加载器的 JSON 字段。
func envelopeRows(oldKey, newKey envelope.EnvelopeKeys, item string) []map[string]any {
	row := func(k envelope.EnvelopeKeys) map[string]any {
		return map[string]any{"Item": item, "Tenant": k.Tenant, "Version": k.Version, "SealKey": k.SealKey,
			"MatchKey": k.MatchKey, "SealCheck": k.SealCheck, "MatchCheck": k.MatchCheck}
	}
	return []map[string]any{row(oldKey), row(newKey)}
}

// oldRowSeed 描述一条合成旧版密文的写入条件。
type oldRowSeed struct {
	repo  data.SecretRepo // 旧版密钥仓储。
	item  string          // 资料用途。
	index int             // 合成序号。
}

// writeOldRows 用旧版密钥真实写入库内密文，返回行标识与合成原值。
func (f *maintFixture) writeOldRows(t *testing.T, oldKey envelope.EnvelopeKeys, item string, count int) ([]int64, []string) {
	t.Helper()
	ring, err := data.NewSecretKeys([]data.SecretKey{{Item: item, Keys: oldKey}})
	if err != nil {
		t.Fatal("构造旧版密封设施失败")
	}
	repo := data.SecretRepo{DB: f.db.Client, Keys: ring}
	out := seededSecrets{}
	for i := 0; i < count; i++ {
		f.writeOldRow(t, oldRowSeed{repo: repo, item: item, index: i}, &out)
	}
	return out.oldIDs, out.oldPlain
}

// writeOldRow 在独立事务写入一条旧版密文，不保留失败部分。
func (f *maintFixture) writeOldRow(t *testing.T, seed oldRowSeed, out *seededSecrets) {
	t.Helper()
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(24 * time.Hour)
	plain := "synthetic-secret-" + strconv.Itoa(seed.index+1)
	kind := ""
	if seed.item == "ID" {
		kind = "PASSPORT"
	}
	// 合成用途不借用其他原单，仅设最小必要依据。
	write := data.SecretWrite{Use: data.SecretUse{Tenant: f.tenantID, Book: f.bookID, Command: 1, Company: "A", Subject: "P1", Scope: "maint", Due: &due},
		Item: seed.item, Kind: kind, Plain: []byte(plain)}
	ref, err := seed.repo.Write(f.ctx, tx, write)
	if err != nil || tx.Commit() != nil {
		t.Fatal("写入合成旧版密文失败", err)
	}
	// 只保留定位与测试核对用原值，不写日志。
	out.oldIDs = append(out.oldIDs, ref.ID)
	out.oldPlain = append(out.oldPlain, plain)
}

// seedRetireTask 登记一条与本轮旧钥范围对应的已批准维护任务。
func (f *maintFixture) seedRetireTask(t *testing.T, item string, version int32, initiator int64) int64 {
	t.Helper()
	f.seedDraftRevision(t, draftRef{book: f.bookID, caseID: 501, revisionID: 501})
	job := f.db.Client.HcmExecution.Create().SetTenantID(f.tenantID).SetBookID(f.bookID).SetRevisionID(501).
		SetInitiatorBindingID(initiator).SetOwnerMemberID(f.memberID).SetInstructionKey(item + "/" + strconv.Itoa(int(version))).
		SetExecutorKey("maintenance").SetHandlerCode("PER_MAINT_RETIRE").SetEffectKey(item + "/" + strconv.Itoa(int(version))).
		SetInputDigest(strings.Repeat("a", 64)).SetDueAt(time.Now().UTC()).SetState("READY").SaveX(f.ctx)
	return job.ID
}
