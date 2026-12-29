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
	sheet := publishIntake58(t, x, 2, 0)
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
}

// browserSuspend 暂停原审批池，再恢复合格人供重派。
func browserSuspend(t *testing.T, x *formal0037, sent object) {
	agent := reviewAgent28(t, x, "resolver", "recover", "exception_return", "execute", "terminate", "entry")
	originalUse0015(t, false)
	approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	originalUse0015(t, true)
}

// browserLock 办理受阻且随后解锁，仍需独立经办恢复。
func browserLock(t *testing.T, e *e2eCase) {
	x := e.x
	id, err := strconv.ParseInt(e.docket, 10, 64)
	ensure(t, err)
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, id)
	sample := &takeoverSample{approvalEnv: x.approvalEnv, officer: x.reader, docket: d, before: x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: e.approved}
	// 已到店且完成亲验后，按批准日期核实锁定。
	report := a.report42(t, e.day, "94")
	a.inspect42(t, report["arrivalId"].(string), 200)
	lock := arrivalLock44(t, x, a, e.day)
	approvalConfirm(t, x.reader, entryAction(e.approved, "BLOCK"))
	x.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
}
