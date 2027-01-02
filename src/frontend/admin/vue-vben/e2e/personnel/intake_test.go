// 0018 第三组只用隔离服务的正式模板和审批手续准备样本。
package server_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perfile"
)

// intakeEnabled 仅对第三组启用补办和受阻样本。
func intakeEnabled() bool {
	return os.Getenv("PER_INTAKE_FIXTURE") == "1"
}

// previousEntryDay 与隔离账套使用同一时区，避免跨日试走时发起日期无效。
func previousEntryDay(t *testing.T) string {
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	return time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
}

// browserFormer 补办昨日的入职和离职，今天从已离职名册重新发起。
func browserFormer(t *testing.T, x *formal0037) {
	job := x.employ0037(t, formalApplicant0037{Name: "合成返聘员"})
	a := x.prepareExit52(t, job)
	// 返聘往返按雇主发布离职流程，恢复和批准职责分开核准。
	if roundMode() == "trip" {
		a.publishExitRule52(t, "co2")
	}
	if roundMode() == "restore" {
		a.grant52(t, x.maker.User.UserID, "restore_exit")
		a.grant52(t, x.account, "restore_exit_approve")
	}
	a.grant52(t, a.account, "confirm_exit")
	a.grant52(t, a.maker.User.UserID, "roster")
	a.last = job.ValidFrom
	a.issue52(t)
	approvalConfirm(t, a.checker, entryAction(a.ready, "CONFIRM_EXIT"))
	// 后续新单仍按当前业务日发起。
	x.day = x.today0037()
}

// browserTemplates 使用正式预发登记，写入一行故意缺少工资的错误样本。
func browserTemplates(t *testing.T, x *formal0037) {
	sheet := publishIntake58(t, x, 12, 0)
	// 同一次签发，前两份原登记保留原有验收口径，后十份只用于分批纠错。
	browserIntakeTen(t, x, sheet)
	sheet[0].Rows = sheet[0].Rows[:3]
	for i, name := range []string{"合成导入员", "合成待改员"} {
		key := sheet[0].Rows[i+1][0]
		sheet[0].Rows[i+1] = []string{key, name, "", "co1", "4001", "post1", "全职", "pay2", "6250.00", x.day, "", "是", "是", ""}
	}
	sheet[0].Rows[2][8] = ""
	raw, err := perfile.Workbook(sheet)
	ensure(t, err)
	root := os.TempDir()
	ensure(t, os.WriteFile(filepath.Join(root, "hire.xlsx"), raw, 0600))
	// 启用模板使用已核准列和保留前导零的公司工号。
	row := openingNameRow60("合成录入员", "0037", "000000000037")
	opening, err := base64.StdEncoding.DecodeString(openingNameContent60(t, row))
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(root, "opening.xlsx"), opening, 0600))
	// 人多的名单超过普通请求的上限，只用来检查，不送核。
	many, err := base64.StdEncoding.DecodeString(openingCrowd(t, row, 1000))
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(root, "opening-many.xlsx"), many, 0600))
}

// browserSuspend 暂停原审批池，再恢复合格人供重派。
func browserSuspend(t *testing.T, x *formal0037, sent object) {
	agent := reviewAgent28(t, x, "resolver", "recover", "exception_return", "execute", "terminate", "entry")
	originalUse0015(t, false)
	approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	originalUse0015(t, true)
}

// approvedVisit 使用已经核准的真实修订和实际执行版本。
func approvedVisit(t *testing.T, e *e2eCase) *registeredExecution {
	x := e.x
	id, err := strconv.ParseInt(e.docket, 10, 64)
	ensure(t, err)
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, id)
	sample := &takeoverSample{approvalEnv: x.approvalEnv, officer: x.reader, docket: d, before: x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)}
	return &registeredExecution{takeoverSample: sample, ready: e.approved}
}

// browserLock 按约到店查验后锁定，另造提前到店查验当场受阻的单据。
func browserLock(t *testing.T, e *e2eCase) {
	x := e.x
	a := approvedVisit(t, e)
	// 已到店且完成亲验后，按批准日期核实锁定。
	report := a.report42(t, e.day, "94")
	a.inspect42(t, report["arrivalId"].(string), 200)
	lock := arrivalLock44(t, x, a, e.day)
	approvalConfirm(t, x.reader, entryAction(e.approved, "BLOCK"))
	x.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
	browserEarly(t, x)
}

// browserEarly 次日的入职单今日报到，保留真实日期并重新开放查验。
func browserEarly(t *testing.T, x *formal0037) {
	day := x.today0037()
	today, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	x.day = today.AddDate(0, 0, 1).Format(time.DateOnly)
	x.person = (formalApplicant0037{Name: "合成提前员"}).applicant0037(14)
	e := e2eIssue(t, x, e2eMode{mode: "SELF"})
	browserActivate(t, x, e.login)
	e.x, e.token = x, e2eLogin(t, x.fixture, e.login, os.Getenv("PER_PASSWORD"))
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eSubmitAndApprove(t, &e)
	// 查验时当天已锁，撤销后应只能重新查验。
	x.day = day
	a := approvedVisit(t, &e)
	lock := arrivalLock44(t, x, a, day)
	report := a.report42(t, day, "95")
	a.inspect42(t, report["arrivalId"].(string), 200)
	x.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
}

// browserIntakeTen 两处缺少工资，改好后只上传未发单的两行，保留原登记。
func browserIntakeTen(t *testing.T, x *formal0037, sheet []perfile.Sheet) {
	rows := sheet[0].Rows
	for i, suffix := range []string{"甲", "乙", "丙", "丁", "戊", "己", "庚", "辛", "壬", "癸"} {
		line := rows[i+3]
		rows[i+3] = []string{line[0], "合成分批" + suffix, "", "co1", "4001", "post1", "全职", "pay2", "6250.00", x.day, "", "是", "是", ""}
	}
	raw, err := perfile.Workbook([]perfile.Sheet{{Name: sheet[0].Name, Rows: [][]string{rows[0], rows[11], rows[12]}}})
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(os.TempDir(), "fixed-two.xlsx"), raw, 0600))
	rows[11][8], rows[12][8] = "", ""
	ten := append([][]string{rows[0]}, rows[3:13]...)
	raw, err = perfile.Workbook([]perfile.Sheet{{Name: sheet[0].Name, Rows: ten}})
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(os.TempDir(), "first-ten.xlsx"), raw, 0600))
}

// browserApprovalAccess 通过原有审批目录发布流程临时收回或恢复证件原件用途。
func browserApprovalAccess(t *testing.T, root string) {
	for _, action := range []string{"revoke", "restore"} {
		file := filepath.Join(root, action)
		if _, err := os.Stat(file); os.IsNotExist(err) {
			continue
		}
		originalUse0015(t, action == "restore")
		ensure(t, os.Rename(file, file+".done"))
	}
}

// roundImport 乙公司现有两位有效候选。登记号按乙公司模板预发，第一行不选上级，另一行漏工资作对照。
func roundImport(t *testing.T, x *formal0037) {
	x.secondPolicy0037(t, "TEMPLATE", "ENTRY", intakeTemplate58(t, x, 0))
	sheets := issueIntake58(t, x, "rule-ENTRY-co2", 2)
	rows := sheets[0].Rows
	rows[1] = []string{rows[1][0], "合成多选员", "", "co2", "4001", "post2", "全职", "pay2", "6250.00", x.day, "", "是", "是", ""}
	rows[2] = []string{rows[2][0], "合成待改员", "", "co2", "4001", "post2", "全职", "pay2", "", x.day, "", "是", "是", ""}
	raw, err := perfile.Workbook(sheets)
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(os.TempDir(), "supervisor.xlsx"), raw, 0600))
}
