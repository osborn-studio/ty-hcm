// 企业有几个启用账套时，只有管着全部账套的另一位管理员才能核对，“唯一管理员”的例外按同一份资格判断。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// linkBooks 三个启用账套。首任管理员管全部，第二位管理员开始时只管初始账套。
type linkBooks struct {
	*linkEnv
	brands [2]int64 // 后来开设的两个品牌账套
	target uint32   // 授权目录已登记、还没有对上人的第三个账号
}

// newLinkBooks 先在只有一个账套时增设第二位管理员，再开两个品牌账套，第二位因此没有管到新账套。
func newLinkBooks(t *testing.T) *linkBooks {
	t.Helper()
	f := personnelFixture(t, linkItems)
	e := &linkBooks{linkEnv: &linkEnv{fixture: f}}
	catalog(t, f, "books")
	registerPerson(t, "paper-1")
	e.firstAdmin(t)
	e.secondAdmin(t)
	e.target, _ = e.account(t, "third_admin", "第三管理员")
	registerManager(t, e.target, "paper-1")
	// 账套在第二位管理员之后开设。
	for i, code := range []string{"BRAND1", "BRAND2"} {
		e.brands[i] = e.open(t, code)
	}
	return e
}

// open 首任管理员凭独立核准开一个账套，受任的管理员还是这位。
func (e *linkBooks) open(t *testing.T, code string) int64 {
	t.Helper()
	db, ctx := e.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.OrgUnit.Query().Where(orgunit.Code("ROOT")).OnlyIDX(ctx)
	org := db.OrgUnit.Create().SetTenantID(1).SetParentID(root).SetCode(code).SetName("品牌" + code).SetType("COMPANY").SaveX(ctx)
	member := db.Membership.Query().Where(membership.UserID(e.ids[0])).OnlyIDX(ctx)
	epoch, now := db.HcmAccountEpoch.GetX(ctx, int64(e.ids[0])).Version, time.Now().UTC()
	item := object{"tenantId": 1, "operatorId": e.ids[0], "memberId": member, "epoch": epoch, "approvalId": "open-" + code,
		"from": now.Add(-time.Minute).Format(time.RFC3339), "until": now.Add(time.Hour).Format(time.RFC3339), "orgId": org.ID,
		"adminId": e.ids[0], "adminMemberId": member, "adminEpoch": epoch, "business": "HR", "purpose": "PRIMARY",
		"includeChildren": true, "evidence": "独立核准第1版"}
	raw, err := json.Marshal([]object{item})
	require.NoError(t, err)
	// 每次开账用新的核准文件。
	file := filepath.Join(t.TempDir(), "approved.json")
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", file)
	id, err := strconv.ParseInt(fmt.Sprint(e.call(t, "books", bookPayload(item, code), 200)["id"]), 10, 64)
	require.NoError(t, err)
	return id
}

// cover 让第二位管理员过一段时间后也管这个账套，零表示立即。
func (e *linkBooks) cover(t *testing.T, book int64, wait time.Duration) {
	t.Helper()
	tx, err := e.db.Client.Tx(viewer.NewSystemViewerContext(t.Context()))
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	e.coverIn(t, tx, book, wait)
	require.NoError(t, tx.Commit())
}

// coverIn 在调用方的事务里写入管理分配、范围和依据，与增设管理员写的是同几行资料，提交时机由调用方决定。
func (e *linkBooks) coverIn(t *testing.T, tx *ent.Tx, book int64, wait time.Duration) {
	t.Helper()
	ctx, a := viewer.NewSystemViewerContext(t.Context()), linkActor(t, e.fixture)
	require.NoError(t, roles.LockDirectory(ctx, tx, a, roles.AccountOperation{TargetID: e.ids[1]}))
	now, err := roles.CurrentTime(ctx, tx, a.TenantID)
	require.NoError(t, err)
	from, until := now.Add(wait), now.Add(wait+20*time.Minute)
	g := tx.HcmGrant.Query().Where(hcmgrant.BookID(book), hcmgrant.RuleKey("hcm:platform:manage"), hcmgrant.RevokedAtIsNil()).OnlyX(ctx)
	member := tx.Membership.Query().Where(membership.UserID(e.ids[1])).OnlyIDX(ctx)
	bind := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.ids[1])), hcmpersonbinding.EndedAtIsNil()).OnlyIDX(ctx)
	// 分配和范围都只引用这个账套已有的管理授权。
	row := tx.HcmAssignment.Create().SetTenantID(g.TenantID).SetBookID(book).SetRoleID(g.RoleID).SetMembershipID(int64(member)).
		SetAssignedBy(int64(a.UserID)).SetBindingID(bind).SetValidFrom(from).SetValidUntil(until).SetReason("也管这个账套").SaveX(ctx)
	day := func(at time.Time) time.Time { return at.UTC().Truncate(24 * time.Hour) }
	tx.HcmMemberScope.Create().SetTenantID(g.TenantID).SetBookID(book).SetRoleID(g.RoleID).SetAssignmentID(row.ID).SetGrantID(g.ID).
		SetScopeKind("BOOK").SetScopeKey(fmt.Sprint(book)).SetSourceVersion(fmt.Sprintf("admin:grant:%d:v%d", g.ID, g.Version)).
		SetReason("也管这个账套").SetValidFrom(from).SetValidUntil(until).SetDateFrom(day(from).AddDate(0, 0, -1)).SetDateTo(day(until).AddDate(0, 0, 1)).ExecX(ctx)
	require.NoError(t, grantbasis.Management(ctx, tx, row, now))
	// 平台角色的启用时段按这个人的全部管理分配重算。
	require.NoError(t, memberwrite.SyncManagement(ctx, tx, memberwrite.Input{TenantID: g.TenantID, BookID: book,
		MembershipID: row.MembershipID, RoleID: g.RoleID, ActorID: int64(a.UserID), At: now}))
}

// coverAll 第二位管理员此刻管全部启用账套，待核清单随之打开。
func (e *linkBooks) coverAll(t *testing.T) {
	t.Helper()
	for _, id := range e.brands {
		e.cover(t, id, 0)
	}
	e.second.call(t, linkPath, nil, 200)
}

// linkInputs 两个旧入口各一份首次对应的申请，都用当前版本。
func (e *linkBooks) linkInputs(t *testing.T) (object, object) {
	t.Helper()
	in := actionInput(detail(t, e.fixture, object{"id": float64(e.target)}), "BIND")
	in["personKey"] = "paper-1"
	edit := editExisting(t, e.fixture, float64(e.target))
	edit["identityAction"], edit["personKey"] = "BIND", "paper-1"
	return in, edit
}

// exempt 两个旧入口都允许首任管理员按例外直接办理。
func (e *linkBooks) exempt(t *testing.T) {
	t.Helper()
	in, edit := e.linkInputs(t)
	e.call(t, previewPath, in, 200)
	e.call(t, editorPath+"/preview", edit, 200)
}

// TestPERPersonLinkPartialAdmin 第二位管理员只管一个账套时打不开待核清单，首任管理员可以按例外办，限制不变。
func TestPERPersonLinkPartialAdmin(t *testing.T) {
	e := newLinkBooks(t)
	linkDenied(t, e.second, linkPath, nil, "403 PERSON_LINK_FORBIDDEN")
	e.exempt(t)
	// 多管一个仍然不是全部。
	e.cover(t, e.brands[0], 0)
	linkDenied(t, e.second, linkPath, nil, "403 PERSON_LINK_FORBIDDEN")
	e.exempt(t)
	// 没有登记的账号和别的人照旧不能走例外。
	other, _ := e.account(t, "worker_a", "合成甲")
	for user, person := range map[uint32]string{other: "paper-1", e.target: "m2"} {
		edit := editExisting(t, e.fixture, float64(user))
		edit["identityAction"], edit["personKey"] = "BIND", person
		linkDenied(t, e.fixture, editorPath+"/preview", edit, "409 ACCOUNT_LINK_REVIEW")
	}
	in, _ := e.linkInputs(t)
	e.call(t, changePath, confirmInput(t, e.fixture, in), 200)
	require.Equal(t, "paper-1", e.bindings(t, e.target)[0].PersonKey)
	// 例外只能办一次，解除后再对应要两人核对。
	editorAction(t, e.fixture, float64(e.target), "UNBIND")
	e.oldPathsClosed(t, e.target, "BIND", "paper-1")
}

// TestPERPersonLinkFullAdmin 第二位管理员管全部账套后，首任管理员在哪个账套直接办都是 409。
func TestPERPersonLinkFullAdmin(t *testing.T) {
	e := newLinkBooks(t)
	e.coverAll(t)
	e.oldPathsClosed(t, e.target, "BIND", "paper-1")
	require.Empty(t, e.bindings(t, e.target))
	// 换到品牌账套也不能绕过，核对资格始终看初始账套。
	brand, id := e.inBrand(t), e.brandAccount(t)
	e.registerBrand(t, id)
	in := actionInput(detail(t, brand, object{"id": float64(id)}), "BIND")
	in["personKey"] = "brand-1"
	linkDenied(t, brand, previewPath, in, "409 ACCOUNT_LINK_REVIEW")
}

// inBrand 首任管理员另开一个登录，选中第一个品牌账套。
func (e *linkBooks) inBrand(t *testing.T) *fixture {
	t.Helper()
	f := directLogin(t, e.fixture, e.login)
	selectForTest(t, f, fmt.Sprint(e.brands[0]))
	return f
}

// brandAccount 归属第一个品牌账套的账号，归属依据与在那个账套开户时相同。
func (e *linkBooks) brandAccount(t *testing.T) uint32 {
	t.Helper()
	id, _ := e.account(t, "brand_member", "合成品牌人员")
	e.db.Client.HcmEvent.Create().SetTenantID(1).SetBookID(e.brands[0]).SetActorKey("synthetic").SetTraceID(fmt.Sprint("brand-", id)).
		SetEventCode("ACCOUNT_CREATE").SetObjectKey(fmt.Sprintf("account:%d", id)).SetNewVersion(1).SetOutcome("COMPLETED").
		SetDetails([]byte(`{"source":"directory"}`)).ExecX(viewer.NewSystemViewerContext(t.Context()))
	return id
}

// registerBrand 部署端为品牌账套登记核准人员和授权目录，登记的只有这一个账号。
func (e *linkBooks) registerBrand(t *testing.T, user uint32) {
	t.Helper()
	book := fmt.Sprint(e.brands[0])
	appendRow(t, "PLAT_VERIFIED_PEOPLE_FILE", object{"tenantId": 1, "bookId": book, "personKey": "brand-1", "name": "合成品牌人员", "evidenceRef": "test-brand"})
	appendRow(t, "PLAT_SCOPE_CATALOG_FILE", object{"tenantId": 1, "bookId": book, "version": "v1", "items": []object{},
		"managers": []object{{"userId": user, "personKey": "brand-1"}}})
}

// appendRow 在部署端核准文件里加一行，写到新的隔离文件。
func appendRow(t *testing.T, key string, row object) {
	t.Helper()
	raw, err := os.ReadFile(os.Getenv(key))
	require.NoError(t, err)
	var rows []any
	require.NoError(t, json.Unmarshal(raw, &rows))
	raw, err = json.Marshal(append(rows, row))
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "approved.json")
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	t.Setenv(key, file)
}

// TestPERPersonLinkIdleAdmin 管着全部账套但此刻不能核对的人不算：身份未知、登记与本人不符、已停用。
func TestPERPersonLinkIdleAdmin(t *testing.T) {
	e := newLinkBooks(t)
	e.coverAll(t)
	// 每种情况之前都先确认两人核对仍然有效，避免上一种情况留下影响。
	for name, person := range map[string]string{"身份未知": "", "登记与本人不符": "m9"} {
		t.Run(name, func(t *testing.T) {
			e.oldPathsClosed(t, e.target, "BIND", "paper-1")
			editCatalog(t, func(c object) { c["managers"] = reregister(c["managers"].([]any), e.ids[1], person) })
			e.exempt(t)
		})
	}
	// 停用不会自动恢复原来的管理资格，放在最后。
	t.Run("已停用", func(t *testing.T) {
		e.oldPathsClosed(t, e.target, "BIND", "paper-1")
		editorAction(t, e.fixture, float64(e.ids[1]), "DISABLE")
		e.exempt(t)
	})
}

// TestPERPersonLinkMergedAdmin 第二位管理员的档案并入首任管理员后是同一个人，管着全部账套也不算。
func TestPERPersonLinkMergedAdmin(t *testing.T) {
	e := newLinkBooks(t)
	e.coverAll(t)
	e.oldPathsClosed(t, e.target, "BIND", "paper-1")
	e.mergeFiles(t)
	e.exempt(t)
}

// mergeFiles 给两位管理员各建一份档案，第二位的已并入首任的。
func (e *linkBooks) mergeFiles(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := e.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	rev := e.origin(t, tx, "0901")
	file := func(key string) *ent.HcmPerPersonCreate {
		return tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonKey(key).
			SetPersonNo("secret-number-" + key).SetDisplayName("合成管理员").SetProofRef("verified")
	}
	// 被并入的档案留着旧标识，指向保留的那一份。
	keep := file("m1").SetState("ACTIVE").SaveX(ctx)
	file("m2").SetState("MERGED").SetCanonicalID(keep.ID).ExecX(ctx)
	require.NoError(t, tx.Commit())
}

// TestPERPersonLinkLaterAdmin 最后一个账套的管理资格还没生效时，第二位管理员此刻不能核对，不算。
func TestPERPersonLinkLaterAdmin(t *testing.T) {
	e := newLinkBooks(t)
	e.cover(t, e.brands[0], 0)
	e.cover(t, e.brands[1], 10*time.Minute)
	linkDenied(t, e.second, linkPath, nil, "403 PERSON_LINK_FORBIDDEN")
	e.exempt(t)
}

// reregister 改掉一位管理员登记的人员，空值表示撤下登记。
func reregister(rows []any, user uint32, person string) []any {
	var out []any
	for _, v := range rows {
		row := v.(object)
		if fmt.Sprint(row["userId"]) != fmt.Sprint(user) {
			out = append(out, row)
			continue
		}
		// 换成另一个人时保留原来的账号。
		if person != "" {
			out = append(out, object{"userId": user, "personKey": person})
		}
	}
	return out
}

// TestPERPersonLinkCoverRace 确认等锁时第二位管理员刚好被加满账套，提交时要按最新资格要求两人核对。
func TestPERPersonLinkCoverRace(t *testing.T) {
	e := newLinkBooks(t)
	e.cover(t, e.brands[0], 0)
	_, edit := e.linkInputs(t)
	e.call(t, editorPath+"/preview", edit, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := e.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// 先占住企业锁，再让确认请求进来等待。
	tx.HcmTenantGuard.Query().Modify(func(q *sql.Selector) { q.ForUpdate() }).OnlyX(ctx)
	result := e.confirm(t, edit)
	waitBlocked(t, tx)
	e.coverIn(t, tx, e.brands[1], 0)
	require.NoError(t, tx.Commit())
	require.Equal(t, "409 ACCOUNT_LINK_REVIEW", <-result)
	require.Empty(t, e.bindings(t, e.target))
}

// confirm 在另一个协程里确认用户编辑，返回状态码和固定原因。
func (e *linkBooks) confirm(t *testing.T, in object) <-chan string {
	t.Helper()
	body, err := json.Marshal(in)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+editorPath+"/apply", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.token)
	out := make(chan string, 1)
	// 协程里不能直接判失败，结果交回主流程核对。
	go func() {
		rec := httptest.NewRecorder()
		e.http.ServeHTTP(rec, req)
		var got object
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		out <- fmt.Sprint(rec.Code, " ", got["reason"])
	}()
	return out
}

// waitBlocked 直到数据库证实有请求在等当前事务的锁。
func waitBlocked(t *testing.T, tx *ent.Tx) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.Eventually(t, func() bool {
		return tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).Modify(func(q *sql.Selector) {
			q.Where(sql.ExprP("EXISTS (SELECT 1 FROM pg_stat_activity WHERE pg_backend_pid() = ANY(pg_blocking_pids(pid)))"))
		}).ExistX(ctx)
	}, 10*time.Second, 10*time.Millisecond)
}
