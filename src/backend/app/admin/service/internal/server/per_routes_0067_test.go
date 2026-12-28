// 第 4 至 10 批的入口按每次办理实际使用的字段反查隔离模式和日志。
package server_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestPER0067Account 核对开户、换票、旧票拒绝、重试和结果回查。
func TestPER0067Account(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	p := observe67(t, x.fixture)
	joiner := pendingActivation24(t, x, "joiner67").user
	p.watch(x.fixture)
	first, one := issue24(t, x.fixture, joiner, "issue-1")
	assertActivationTicket24(t, x.fixture, joiner, ticket24{first, one})
	second, two := issue24(t, x.fixture, joiner, "issue-2")
	// 两张票都不得出现在失败报告或重放中。
	p.markers["旧票"], p.markers["新票"] = one, two
	pair := activationPair24{joiner: joiner, first: ticket24{first, one}, second: ticket24{second, two}}
	assertActivationRetry24(t, x.fixture, pair)
	assertActivationResult24(t, x.fixture, joiner, pair.second)
	p.inspect67()
}

// TestPER0067Self 经本人账号保存，重放和异义拒绝后逐块归单。
func TestPER0067Self(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{Card: randomDigits67(16), Phone: "+86139" + randomDigits67(8)})
	v, f := x.selfOpen0035(t, x.register0037(t))
	p := applicant67(t, x)
	p.watch(f)
	selfSaveFlow0035(t, x, v, f)
	p.markers["改后手机号"] = "13900000002"
	// 不同图片分别核对分块和归单阶段。
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		body := draftImage(t)
		p.photo(body)
		v.selfPhotoBytes37(t, f, kind, body)
	}
	selfDeclareFlow0035(t, v, f)
	p.inspect67()
}

// TestPER0067Proxy 经办人代录和签署后，由本人确认，复查两套权限。
func TestPER0067Proxy(t *testing.T) {
	x, v := formalProxy0036(t)
	p := applicant67(t, x)
	p.watch(x.reader)
	x.submitProxy0036(t, v)
	p.photo(v.body)
	f := x.activateProxy0036(t, v)
	p.watch(f)
	view := v.selfRead0037(t, f)
	selfProxyView0035(t, x, view)
	selfProxyConfirm0035(t, v, f, view)
	p.inspect67()
}

// TestPER0067Reschedule 同一理由重送和回读只能指向唯一子单。
func TestPER0067Reschedule(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	p := applicant67(t, x)
	p.watch(v.reader)
	p.markers["改期说明"] = "合成改期" + rand.Text()
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID),
		"day": original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly), "reason": p.markers["改期说明"], "requestId": rand.Text()}
	out := v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 200)
	x.checkDateSubmit41(t, v, q, out)
	p.inspect67()
}

// TestPER0067Move 核对调岗的提交、审批和岗位实际交接。
func TestPER0067Move(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.grant7(t, a.reader, "transfer", "a")
	a.grant7(t, a.checker, "transfer_approve", "a")
	a.rule7(t, "transfer", "")
	a.advance7(t, 1)
	before := a.segment7("PRIMARY")
	seat := a.seat44(t, before.ID)
	// 使用本次独有的异动说明核查审批至执行全过程。
	p := applicant67(t, a.formal0037)
	p.markers["异动说明"] = "合成异动" + rand.Text()
	q := a.postInput44()
	q["reason"] = p.markers["异动说明"]
	a.apply7(t, a.send7(t, movePath44, q))
	a.postResult44(t, before, seat)
	p.inspect67()
}

// TestPER0067Exit 经终审和实际离职确认，到期按七项办结证据清除原件。
func TestPER0067Exit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(items []object) []object { return followupHandleExtend(formalExitCatalog52(items)) }})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	p := applicant67(t, a.formal0037)
	// 七项结清由既有责任人按正式直授办理，不借终审或离职确认资格。
	a.grant52(t, a.maker.User.UserID, "handle")
	p.markers["到期说明"] = "合成到期说明"
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	a.settlementBoundary56(t)
	p.inspect67()
}

// TestPER0067Card 名册旧值、核看、换卡及撤权共用本次探针。
func TestPER0067Card(t *testing.T) {
	catalog := func(rows []object) []object { return cardCatalog27(dailyCatalog61(rows)) }
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog})
	p := observe67(t, x.fixture)
	p.markers["原卡"], p.markers["新卡"] = "000001234567", "0000123412341234"
	x.changeCard62(t)
	p.inspect67()
}

// TestPER0067Roster 从批量启用到名册导出，明文只在授权工作簿内交付。
func TestPER0067Roster(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	p := observe67(t, x.fixture)
	p.markers["名册手机"] = "13800000001"
	x.dailyFile64(t, []string{"name", "phone"}, []string{"合成上级", p.markers["名册手机"]})
	p.inspect67()
}

// TestPER0067Import 错误报告须能定位错误但不得抄录错误单元格。
func TestPER0067Import(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireFile57(t, x)
	p := observe67(t, x.fixture)
	p.watch(x.reader)
	p.watchFiles67(x.reader)
	p.markers["误填证件"], p.markers["误填卡号"] = document0037(671), randomDigits67(16)
	p.markers["误填手机"] = "139" + randomDigits67(8)
	sheet[0].Rows[1][8] = p.markers["误填手机"]
	sheet[0].Rows[1][9], sheet[0].Rows[2][9] = p.markers["误填证件"], p.markers["误填卡号"]
	q := uploadIntake57(t, x, sheet)
	out := x.reader.call(t, intakePath57+"preview", q, 200)
	// 解开实际工作簿，不能靠扫描压缩文件宣称通过。
	report := readIntake57(t, out)[0].Rows
	if len(report) < 3 {
		t.Fatal("未逐行反馈错误")
	}
	p.scan("导入错误报告", fmt.Sprint(report))
	p.inspect67()
}

// applicant67 证件、卡、两种手机号表示均按本单真实输入反查。
func applicant67(t *testing.T, x *formal0037) *probe67 {
	p := observe67(t, x.fixture)
	p.markers["证件"], p.markers["卡号"] = x.person.Identity, x.person.Card
	p.markers["手机"], p.markers["本地号"] = x.person.Phone, strings.TrimPrefix(x.person.Phone, "+86")
	return p
}

// inspect67 不把前置建档的查阅混入本步动作，检查本次完整日志和全部存储。
func (p *probe67) inspect67() {
	p.scan("运行日志", p.logs.String())
	p.scan("拒绝报告", p.replies.String())
	p.database()
	// 平台授权请求只准出现方法和长度，其他行全部按人事结构化日志验证。
	audit := *p
	audit.logs = bytes.Buffer{}
	audit.logs.Write(platformLine67.ReplaceAll(p.logs.Bytes(), nil))
	p.t.Logf("完整日志链 %d，旁路核对 HTTP %d", len(audit.traces()), len(p.seen))
}

// 平台公共入口的标准日志前缀、方法和长度，不接收路径或参数。
var platformLine67 = regexp.MustCompile(`(?m)^[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} PLAT (GET|POST) bytes=[0-9]+\n`)
