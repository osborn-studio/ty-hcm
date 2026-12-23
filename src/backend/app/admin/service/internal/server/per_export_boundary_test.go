// 真实导出领取的负向边界：跨账、换绑、他人会话和资格收回后，原文件与原号进度只接受 401、403、404 的受控拒绝。
package server_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	// 事务安全关闭、直授与绑定实体用于隔离库内的真实回读和合成换绑。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// exportClaim 一次真实领取所需的回环连接、持有人会话和原受理回执。
type exportClaim struct {
	server *httptest.Server // 本机回环连接
	token  string           // 持有人凭据，空串表示未登录
	issued object           // 原签发回执，含请求号、批次、版本和摘要
}

// progress 按原请求号回查真实进度。
func (c exportClaim) progress() exportReply {
	return exportPost(c.server, c.token, exportProgressPath, object{"requestId": c.issued["requestId"]})
}

// download 凭原受理凭证请求下载原文件。
func (c exportClaim) download() exportReply {
	return exportPost(c.server, c.token, exportDownloadPath, payrollExportDownloadBody(c.issued))
}

// requireProgress 受理查询独立于会话与资格：按原号回查必须返回同一份受理回执。
func (c exportClaim) requireProgress(t *testing.T) {
	t.Helper()
	requirePayrollExportSame(t, c.issued, requirePayrollExportStatus(t, c.progress(), 200))
}

// requireClaimed 持有人凭原凭证必须领到原签发文件。
func (c exportClaim) requireClaimed(t *testing.T) object {
	t.Helper()
	c.requireProgress(t)
	return requirePayrollExportDownload(t, c.server, c.token, c.issued)
}

// requireDownloadRefused 只接受受控拒绝的下载回执，且不得带出文件或签发摘要。
func (c exportClaim) requireDownloadRefused(t *testing.T, scene string) {
	t.Helper()
	requireExportRefused(t, c.download(), scene)
}

// requireRefused 原号进度和原凭证下载必须同时被受控拒绝。
func (c exportClaim) requireRefused(t *testing.T, scene string) {
	t.Helper()
	requireExportRefused(t, c.progress(), scene+"进度")
	requireExportRefused(t, c.download(), scene+"下载")
}

// requireExportRefused 只把 401、403、404 当作受控拒绝：助手保留值 0、服务错误和任何成功码都不构成拒绝证据。
func requireExportRefused(t *testing.T, got exportReply, scene string) {
	t.Helper()
	if got.code != 401 && got.code != 403 && got.code != 404 {
		t.Fatalf("%s期望受控拒绝 401、403、404，实际 %d 原因 %v", scene, got.code, got.body["reason"])
	}
	// 被拒回执只允许错误正文，文件内容、文件名、版本和摘要一律不得出现。
	for _, key := range []string{"content", "name", "version", "digest"} {
		// 这些键只要出现且不是 null 就算泄露，空串也不接受。
		if value, ok := got.body[key]; ok && value != nil {
			t.Fatalf("%s的拒绝回执泄露了 %s", scene, key)
		}
	}
}

// requireSameExportFile 后续领取必须与首次领到的原文件逐项一致，重启、会话更新或资格恢复都不重新生成文件。
func requireSameExportFile(t *testing.T, want, got object) {
	t.Helper()
	// 名称、内容、版本和摘要共同标识同一份原签发文件。
	for _, key := range []string{"name", "content", "version", "digest"} {
		// 首次领取已由共享助手核对非空，这里只要求后续领取逐项相同。
		if got[key] == nil || got[key] != want[key] {
			t.Fatal("后续领取到的不是原签发文件", key)
		}
	}
}

// exportBoundary 同一份真实签发样本及其查阅人当前会话，供连续的领取断言共用。
type exportBoundary struct {
	a     *approvalEnv // 真实入职、授权和账套环境
	spec  object       // 真实入职及主核算范围
	claim exportClaim  // 查阅人当前会话的领取句柄
	first object       // 本人首次领到的原文件
}

// newExportBoundary 为查阅人当前会话建立回环连接，样本尚未签发。
func newExportBoundary(t *testing.T, a *approvalEnv, spec object) *exportBoundary {
	t.Helper()
	claim := exportClaim{server: httptest.NewServer(a.reader.http), token: a.reader.token}
	t.Cleanup(claim.server.Close)
	return &exportBoundary{a: a, spec: spec, claim: claim}
}

// issuedExportBoundary 建立真实工资签发样本，并记录本人首次领到的原文件。
func issuedExportBoundary(t *testing.T, a *approvalEnv, spec object) *exportBoundary {
	t.Helper()
	b := newExportBoundary(t, a, spec)
	// 受理、后台生成和按号回查直至完成均沿用共享的真实签发助手。
	b.claim.issued = issuePayrollExport(t, b.claim.server, a, spec).reply
	b.first = b.claim.requireClaimed(t)
	return b
}

// newRosterExportBoundary 建立普通名册签发样本：补齐独立下载资格后受理真实文件，并记录本人首次领到的原件。
func newRosterExportBoundary(t *testing.T, a *approvalEnv, spec object) *exportBoundary {
	t.Helper()
	// 普通名册的生成资格不含下载资格，须另行独立授予。
	perDirect(t, a.fixture, payrollReaderID(t, a), "export_download")
	b := newExportBoundary(t, a, spec)
	b.claim.issued = rosterExportCreate(t, b.claim.server, b.claim.token, rosterExportQuery(t, a, spec))
	b.first = rosterExportDownload(t, b.claim.server, b.claim.token, b.claim.issued)
	rosterExportCheckWorkbook(t, b.first, b.claim.issued)
	return b
}

// requireSameFile 后续领取必须与本人首次领到的原文件逐项一致。
func (b *exportBoundary) requireSameFile(t *testing.T, file object) {
	t.Helper()
	requireSameExportFile(t, b.first, file)
}

// reselect 查阅人用当前令牌真实切换账套并换用新令牌，返回随之作废的旧令牌。
func (b *exportBoundary) reselect(t *testing.T, book any) string {
	t.Helper()
	stale := b.claim.token
	b.a.reader.token = b.a.reader.call(t, "books/select", object{"bookId": book}, 200)["access_token"].(string)
	b.claim.token = b.a.reader.token
	return stale
}

// relogin 查阅人以自己的登录重新建立会话，领取句柄随之换用新令牌。
func (b *exportBoundary) relogin(t *testing.T) {
	t.Helper()
	// 登录不携带旧凭据，避免把已失效的令牌带入新会话。
	fresh := *b.a.reader
	fresh.token = ""
	b.a.reader.token = fresh.call(t, "login", fresh.login, 200)["access_token"].(string)
	b.claim.token = b.a.reader.token
}

// requireStaleRefused 已作废的旧令牌不得回查原号进度，也不得领取原文件。
func (b *exportBoundary) requireStaleRefused(t *testing.T, stale, scene string) {
	t.Helper()
	(exportClaim{server: b.claim.server, token: stale, issued: b.claim.issued}).requireRefused(t, scene)
}

// requireRestarted 重建人事服务并用查阅人自己的登录重建会话：重启前的令牌被拒，新会话领到同一份原文件。
func (b *exportBoundary) requireRestarted(t *testing.T) {
	t.Helper()
	stale := b.claim.token
	restartPersonnel(t, b.a.reader)
	// 原回环连接仍挂着旧处理链，关闭后只经重启后的服务领取。
	b.claim.server.Close()
	b.claim = exportClaim{server: httptest.NewServer(b.a.reader.http), token: b.a.reader.token, issued: b.claim.issued}
	t.Cleanup(b.claim.server.Close)
	// 令牌只对原进程有效，重启后的服务不再承认。
	b.requireStaleRefused(t, stale, "重启前令牌")
	b.requireSameFile(t, b.claim.requireClaimed(t))
}

// requirePrimaryReselected 重新选回原核算账套属于会话更新：切换前的令牌作废，新会话按原凭证仍能领到同一份文件。
func (b *exportBoundary) requirePrimaryReselected(t *testing.T, scene string) {
	t.Helper()
	stale := b.reselect(t, fmt.Sprint(b.a.book.ID))
	b.requireStaleRefused(t, stale, scene)
	b.requireSameFile(t, b.claim.requireClaimed(t))
}

// requireCrossBookRefused 开立汇总账套、补齐查阅资格并真实切换：同账号可以查看同源分段，但受理和领取都不得跨账；切回原账套后原凭证恢复有效。
func (b *exportBoundary) requireCrossBookRefused(t *testing.T) {
	t.Helper()
	book := payrollSummaryBook(t, b.a, b.spec)
	payrollSummaryAccess(t, b.a, book)
	// 切换使原令牌对作废；汇总账套内的查看资格来自真实成员范围。
	stale := b.reselect(t, book)
	b.requireStaleRefused(t, stale, "切换前令牌")
	b.requireSummaryRefused(t)
	// 切回原核算账套后原凭证恢复有效，证明拒绝只来自跨账而不是会话损坏。
	b.requirePrimaryReselected(t, "切回前令牌")
}

// requireSummaryRefused 汇总账套内查看可用，但不能受理新签发，原核算账套受理的原号进度和原凭证下载也一律被拒。
func (b *exportBoundary) requireSummaryRefused(t *testing.T) {
	t.Helper()
	// 查看资格可以跨账使用；受理权不能，汇总账套只读。
	snapshot := requireExportView(t, b.a, b.spec, true)["snapshot"]
	request := exportCreateBody(payrollQuery(b.spec), snapshot)
	requireExportRefused(t, exportPost(b.claim.server, b.claim.token, exportCreatePath, request), "汇总账套新签发")
	// 原核算账套的受理记录、文件和签发摘要都不得跨账带出。
	b.claim.requireRefused(t, "汇总账套")
}

// requireClaimControls 换绑前立对照：本人凭原凭证可领到文件，未登录会话和独立审批人的会话均被拒领。
func (b *exportBoundary) requireClaimControls(t *testing.T) {
	t.Helper()
	b.requireSameFile(t, b.claim.requireClaimed(t))
	// 未登录会话连受理查询也不能进行。
	(exportClaim{server: b.claim.server, issued: b.claim.issued}).requireRefused(t, "未登录会话")
	// 独立审批人持有审批资格和自己的有效会话，仍不能代领他人的原文件。
	(exportClaim{server: b.claim.server, token: b.a.checker.token, issued: b.claim.issued}).requireRefused(t, "他人会话")
}

// requireReboundRefused 新绑定不继承旧绑定的直授：重新登录后先没有查看资格；经真实流程重新授齐三项资格并主动选回原账套后，
// 新签发可正常受理并下载，而旧绑定受理的原号进度和原凭证下载仍被拒绝。
func (b *exportBoundary) requireReboundRefused(t *testing.T) {
	t.Helper()
	b.claim.requireRefused(t, "换绑后新会话")
	// 旧绑定的直授不随同一自然人带入新绑定，此刻连查看资格也没有。
	payrollPreview(t, b.a.reader, payrollQuery(b.spec), 403)
	restoreExportQualifications(t, b.a)
	// 重新授权不会替会话自动选账：待选账阶段原号进度和原凭证下载仍被拒绝。
	b.claim.requireRefused(t, "重新授权待选账")
	// 换绑后的首次登录没有业务候选，须用当前会话主动选回原账套换取新令牌。
	b.reselect(t, fmt.Sprint(b.a.book.ID))
	// 三项资格齐备后查看和新签发均恢复正常。
	requireExportView(t, b.a, b.spec, false)
	fresh := issuePayrollExport(t, b.claim.server, b.a, b.spec)
	requirePayrollExportDownload(t, b.claim.server, b.claim.token, fresh.reply)
	// 旧绑定受理的原文件不因重新授权而恢复可见。
	b.claim.requireRefused(t, "重新授权后")
}

// requireRevoked 只收回一项资格：其余资格仍在有效期内，受理查询保留，查看按该项独立变化，领取被拒绝。
func (b *exportBoundary) requireRevoked(t *testing.T, step exportQualification) {
	t.Helper()
	revokeExportItem(t, b.a, step.item)
	// 其余资格必须仍然有效，拒绝只能来自被收回的这一项。
	for _, item := range step.keep {
		requireExportGrantActive(t, b.a, item)
	}
	// 受理查询不依赖任何资格；查看与领取各自独立判定。
	b.claim.requireProgress(t)
	b.claim.requireDownloadRefused(t, "收回"+step.item)
	payrollPreview(t, b.a.reader, payrollQuery(b.spec), step.view)
}

// requireExportView 用真实工资预览核对查看资格并返回预览：汇总账套只读展示同源分段且不可采用，原核算账套给出可采用结论。
func requireExportView(t *testing.T, a *approvalEnv, spec object, summary bool) object {
	t.Helper()
	reply := payrollPreview(t, a.reader, payrollQuery(spec), 200)
	// 两种账套的同源行都须来自真实入职，采用结论随账套用途不同。
	if summary {
		checkPayrollSummaryReply(t, a, spec, reply)
	} else {
		checkPayrollReply(t, a, spec, reply)
	}
	return reply
}

// exportBinding 回读查阅人当前唯一有效的自然人绑定，供直授定位和合成换绑共用。
func exportBinding(t *testing.T, a *approvalEnv) *ent.HcmPersonBinding {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(payrollReaderID(t, a))), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
}

// rebindExportReader 仅供合成测试夹具：真实换绑入口拒绝改绑到同一自然人，故按其写入方式在隔离库的同一事务内，
// 以版本条件结束查阅人当前绑定，再用同一自然人和原核验记录复建新绑定；账号代次保持不变，以便单独核对受理记录对原绑定的归属。
func rebindExportReader(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := exportBinding(t, a)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 旧段与新段取同一办理时刻，并略早于现在以保证新段已经生效。
	at := time.Now().UTC().Add(-time.Second)
	// 与真实换绑一致：以版本条件结束当前段并推进其版本。
	ensure(t, tx.HcmPersonBinding.UpdateOneID(old.ID).Where(hcmpersonbinding.VersionEQ(old.Version), hcmpersonbinding.EndedAtIsNil()).SetEndedAt(at).AddVersion(1).Exec(ctx))
	// 新段沿用同一自然人和原核验记录，当前唯一索引保证同一账号只有一条有效绑定。
	ensure(t, tx.HcmPersonBinding.Create().SetUserID(old.UserID).SetPersonKey(old.PersonKey).SetEvidenceRef(old.EvidenceRef).SetBoundAt(at).Exec(ctx))
	ensure(t, tx.Commit())
	requireExportRebound(t, a, old)
}

// requireExportRebound 回读换绑结果：旧段已结束且版本推进，新段是同一自然人、已经生效，且为账号唯一的有效绑定。
func requireExportRebound(t *testing.T, a *approvalEnv, old *ent.HcmPersonBinding) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	before := db.HcmPersonBinding.GetX(ctx, old.ID)
	current := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(old.UserID), hcmpersonbinding.EndedAtIsNil()).AllX(ctx)
	// 旧段必须真实关闭，当前有效段必须恰好一条且不是原记录。
	if before.EndedAt == nil || before.Version != old.Version+1 || len(current) != 1 || current[0].ID == old.ID {
		t.Fatal("同账号换绑未关闭旧绑定或未复建唯一新绑定")
	}
	// 新段必须是同一自然人的已生效绑定。
	if current[0].PersonKey != old.PersonKey || current[0].BoundAt.After(time.Now()) {
		t.Fatal("新绑定不是同一自然人的已生效绑定")
	}
}

// activeExportGrant 回读查阅人当前绑定下指定事项唯一有效的直授原件编号和版本，供真实撤销流程出示。
func activeExportGrant(t *testing.T, a *approvalEnv, item string) (int64, int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(payrollReaderID(t, a))), hcmdirectgrant.BindingID(exportBinding(t, a).ID),
		hcmdirectgrant.ItemID(item), hcmdirectgrant.Effect("ALLOW"), hcmdirectgrant.RevokedAtIsNil()).OnlyX(ctx)
	if !row.ValidUntil.After(time.Now()) {
		t.Fatal("直授原件已过期", item)
	}
	return row.ID, row.Version
}

// requireExportGrantActive 指定事项的直授必须仍然有效且未撤销，用以证明拒绝不是来自该项资格。
func requireExportGrantActive(t *testing.T, a *approvalEnv, item string) {
	t.Helper()
	activeExportGrant(t, a, item)
}

// revokeExportItem 经真实直授撤销流程收回查阅人指定事项的当前资格，记录与版本取自隔离库中的直授原件。
func revokeExportItem(t *testing.T, a *approvalEnv, item string) {
	t.Helper()
	id, version := activeExportGrant(t, a, item)
	// 撤销请求体与下载资格撤销同构，沿用既有真实撤销助手。
	revokePayrollDownload(t, a, object{"id": id, "version": version})
}

// restoreExportItem 经真实直授流程为查阅人当前绑定重新授予指定事项，业务日沿用首次签发的口径。
func restoreExportItem(t *testing.T, a *approvalEnv, item string) {
	t.Helper()
	// 名册查看须覆盖完整工资期间，签发与下载是同一口径的独立文件动作。
	if item == "per.roster" {
		payrollRosterGrant(t, a.fixture, payrollReaderID(t, a), a.book.TimeZone)
		return
	}
	payrollExportGrant(t, a, strings.TrimPrefix(item, "per."))
}

// restoreExportQualifications 新绑定不继承旧绑定的直授，经真实流程重新授齐名册查看、工资签发和下载三项资格。
func restoreExportQualifications(t *testing.T, a *approvalEnv) {
	t.Helper()
	// 三项资格按首次签发同一口径逐一重新授予。
	for _, item := range exportQualificationItems() {
		restoreExportItem(t, a, item)
	}
}

// exportQualification 一轮资格核对：只收回一项直授，并要求其余资格仍然有效。
type exportQualification struct {
	item string   // 本轮收回的直授事项
	view int      // 名册预览的期望状态
	keep []string // 必须仍然有效的其他直授事项
}

// exportQualificationSteps 下载、查看、签发资格轮流收回；只有收回查看时名册预览才被拒绝。
func exportQualificationSteps() []exportQualification {
	return []exportQualification{
		{item: "per.payroll_download", view: 200, keep: []string{"per.roster", "per.payroll_issue"}},
		{item: "per.roster", view: 403, keep: []string{"per.payroll_issue", "per.payroll_download"}},
		{item: "per.payroll_issue", view: 200, keep: []string{"per.roster", "per.payroll_download"}},
	}
}

// exportQualificationItems 工资文件涉及的三项直授事项：名册查看、签发和下载。
func exportQualificationItems() []string {
	return []string{"per.roster", "per.payroll_issue", "per.payroll_download"}
}

// rosterExportFilter 沿用普通名册导出的原筛选：按到岗日和工号查询。
func rosterExportFilter(spec object) object {
	return object{"day": spec["arrivalDate"], "staffNo": "0007"}
}

// TestPERExportBoundaryCrossBook 重启和会话更新后本人仍可领到原文件；真实切换到已获资格的汇总账套后，同账号原号进度和原凭证下载均被拒绝。
func TestPERExportBoundaryCrossBook(t *testing.T) {
	a, spec, _ := livePayrollExport(t)
	b := issuedExportBoundary(t, a, spec)
	// 进程重启后旧令牌随原进程会话失效，重新登录的本人仍可领到同一份原文件。
	b.requireRestarted(t)
	// 同一账套重新选账属于会话更新：旧令牌失效，新会话的真实领取不受影响。
	b.requirePrimaryReselected(t, "重新选账前令牌")
	// 开立汇总账套、补齐查阅资格并真实切换：查看可以跨账，受理和领取不得跨账；切回后原凭证恢复有效。
	b.requireCrossBookRefused(t)
}

// TestPERExportBoundaryRebind 独立样本：本人下载成功、未登录和他人会话拒领先立对照；同账号关闭旧绑定并复建同人新绑定后，
// 旧令牌作废，重新登录并重新授齐资格的原号进度和原凭证下载仍被拒绝。
func TestPERExportBoundaryRebind(t *testing.T) {
	a, spec, _ := livePayrollExport(t)
	b := issuedExportBoundary(t, a, spec)
	// 换绑前立对照：本人可领，未登录会话和独立审批人的会话均被拒领。
	b.requireClaimControls(t)
	// 同账号关闭旧绑定并复建同人新绑定，换绑前的令牌立即随绑定戳失效。
	stale := b.claim.token
	rebindExportReader(t, a)
	b.requireStaleRefused(t, stale, "换绑前令牌")
	// 重新登录后核对新绑定下的受理、查看和领取。
	b.relogin(t)
	b.requireReboundRefused(t)
}

// TestPERExportBoundaryQualifications 受理查询、查看、签发和下载资格彼此独立：每轮只收回一项即拒绝领取，受理查询保留，恢复后原文件仍可领到。
func TestPERExportBoundaryQualifications(t *testing.T) {
	a, spec, _ := livePayrollExport(t)
	b := issuedExportBoundary(t, a, spec)
	// 下载、查看、签发资格轮流收回，缺少任何一项都不能领到原文件。
	for _, step := range exportQualificationSteps() {
		b.requireRevoked(t, step)
		// 恢复该项资格后不重新签发，原文件按原版本和摘要恢复可领。
		restoreExportItem(t, a, step.item)
		b.requireSameFile(t, b.claim.requireClaimed(t))
	}
}

// TestPERExportBoundaryRosterViewLost 普通名册签发后只收回名册查看资格：下载资格仍在也须拒绝领取，受理查询保留，恢复查看后原文件可领。
func TestPERExportBoundaryRosterViewLost(t *testing.T) {
	a, spec := rosterExportSession(t)
	b := newRosterExportBoundary(t, a, spec)
	// 只收回名册查看资格，独立的下载资格必须仍然有效。
	revokeExportItem(t, a, "per.roster")
	requireExportGrantActive(t, a, "per.export_download")
	// 名册页面随查看资格一起不可见；受理查询保留，但原文件不得领取。
	requireExportRefused(t, exportPost(b.claim.server, b.claim.token, rosterPath+"list", rosterExportFilter(spec)), "名册页面")
	b.claim.requireProgress(t)
	b.claim.requireDownloadRefused(t, "缺少名册查看资格")
	// 恢复查看后不重新生成，原文件按原版本和摘要恢复可领。
	perDirect(t, a.fixture, payrollReaderID(t, a), "roster")
	b.requireSameFile(t, b.claim.requireClaimed(t))
}
