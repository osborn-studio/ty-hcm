// 新员工导入消费 0057 文件、0058 组选取和独立登记核验结果。此处不写账号或发单。
package service

import (
	"go-wind-admin/app/admin/service/internal/data"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// HireMatch 来自 0023 的本人、已有账号和原登记核实结果，不能从上传直接推断。
type HireMatch struct {
	Registration, Subject string // 预发登记及已核主体
	Login                 string // 登记对应的原文登录名
	Account               int64  // 已核确属本人的账号，空登录名须为零
	Decision              string // NEW、ORIGINAL、REHIRE 或未核清
	Suspect               bool   // 企业内其他批次存在同名同安排或可疑账号
	Verified              int64  // HR 逐人核实依据
	Original              string // 经核实关联原登记
}

// HireIndex 按物理行一次加载本批证据，历史及相似登记查全企业。
type HireIndex struct {
	Index   directory.ImportIndex // 预检范围、原件和历史
	Matches map[int]HireMatch     // 逐人核实结论
}

// HireNotice 只含本批位置、稳定组键和操作提示，禁止返回姓名、账号和工资。
type HireNotice struct {
	Row                      int    // 本批物理行
	Key, State               string // 组键和去向
	Shortage, NeedSupervisor bool   // 送审前再核，不在发单预占
}

// hireLine 只保存服务端已解析的输入，受原件的授权和截止限制。
type hireLine struct {
	visible bool                   // 已核本行公司、门店、字段和登记
	row     perfile.Row            // 仅用于同一笔发单
	person  perfile.ImportIdentity // 原人和账套
	match   HireMatch              // 账号及核实依据
	notice  HireNotice             // 行位置和提示
}

// HirePreview 不允许从前端构造已选组和登记内容。
type HirePreview struct {
	first    time.Time            // 服务端首传时点
	labels   []data.NameKeys      // 已核权的目录名
	deadline time.Time            // 原上传及报告共同截止
	plan     directory.ImportPlan // 0058 封存的组与受理选择
	lines    []hireLine           // 原文件顺序
}

// Snapshot 只向客户端提供选组所需的原快照号。
func (p HirePreview) Snapshot() string { return p.plan.Snapshot }

// Report 返回与本次预检相同的安全问题清单，存取时仍须按原件核权及计期。
func (p HirePreview) Report() []byte { return p.plan.Report() }

// Notices 回传按行的只读结果，换内容指回原单而不创建新尝试。
func (p HirePreview) Notices() []HireNotice {
	groups := make(map[string]directory.ImportChoice, len(p.plan.Groups))
	for _, g := range p.plan.Groups {
		groups[g.Key] = g
	}
	// 受理过的原组不再产生选组指令。
	out := make([]HireNotice, len(p.lines))
	for i, v := range p.lines {
		n := v.notice
		if n.State == "" {
			g := groups[n.Key]
			n.State = g.State
			if g.Changed {
				n.State = "ORIGINAL"
			}
		}
		out[i] = n
	}
	return out
}

// ReviewHires 禁止旧来源或启用名单进入新开户，整批只调用一次外部核验。
func ReviewHires(b directory.ImportPreflight, raw []byte, now time.Time, inspect func([]perfile.Row) (HireIndex, error)) (HirePreview, error) {
	if b.Layout != perfile.HireLayout || inspect == nil {
		return HirePreview{}, roles.ErrInvalid
	}
	var p HirePreview
	plan, err := b.Plan(raw, now, func(rows []perfile.Row) (directory.ImportIndex, error) {
		x, e := inspect(perfile.CloneRows(rows))
		if e != nil {
			return directory.ImportIndex{}, e
		}
		// 已核明细仅提供给原模板的真实行。
		p.lines = x.check(rows)
		return x.Index, nil
	})
	if err != nil {
		return HirePreview{}, err
	}
	p.plan = plan
	return p, nil
}

// hireCounts 只列待核候选，不以相似条件替代本人或原登记。
type hireCounts struct {
	names            map[[6]string]int // 同名同用工安排
	logins, subjects map[string]int    // 同登录名或主体
	accounts, proofs map[int64]int     // 同一真实账号，覆盖登录别名
}

// arrangement 不使用登记号、行序、登录名或工资把同一安排拆开。
func arrangement(r perfile.Row) [6]string {
	v := r.Values
	return [6]string{v["姓名"], v["公司"], v["门店"], v["岗位"], v["用工类型"], v["入职日期"]}
}

// counts 检查原件全部行，不能靠仅选择一行避开同账号核实。
func (x HireIndex) counts(rows []perfile.Row) hireCounts {
	c := hireCounts{names: map[[6]string]int{}, logins: map[string]int{}, subjects: map[string]int{}, accounts: map[int64]int{}, proofs: map[int64]int{}}
	for _, r := range rows {
		c.names[arrangement(r)]++
		c.logins[r.Values["登录账号"]]++
		c.subjects[x.Index.Facts[r.Line].Subject]++
		c.accounts[x.Matches[r.Line].Account]++
		c.proofs[x.Matches[r.Line].Verified]++
	}
	return c
}

// check 受限组交原有预检阻断，保留不同的业务指引。
func (x *HireIndex) check(rows []perfile.Row) []hireLine {
	c := x.counts(rows)
	lines := make([]hireLine, len(rows))
	for i, r := range rows {
		v := hireLine{visible: x.Index.Reviews[r.Line].Checked, row: r, person: x.Index.Facts[r.Line], match: x.Matches[r.Line]}
		v.notice = x.notice(v, c)
		// 路由和清单使用同一个决定。已标核实的行交给通用预检，不重复报错。
		switch v.notice.State {
		case "VERIFY", "REHIRE", "ORIGINAL":
			if !x.Index.Reviews[r.Line].VerifyPerson {
				rows[i].Issues = append(rows[i].Issues, perfile.Issue{Column: 1, Code: v.notice.State})
			}
		}
		lines[i] = v
	}
	return lines
}

// notice 已经受理的登记在本次获权后按历史摘要回查，不能再次发起。
func (x HireIndex) notice(v hireLine, c hireCounts) HireNotice {
	r, review := v.row, x.Index.Reviews[v.row.Line]
	n := HireNotice{Row: r.Line, Key: v.person.Origin(x.Index.Tenant)}
	if !review.Checked || len(r.Issues) > 0 {
		n.State = "FAILED"
		return n
	}
	// 原组即使换了登录名，也只允许指回原单，不按新账号再次认人。
	state := x.Index.History[n.Key].Record.State
	if state == "ACCEPTED" || state == "APPLIED" {
		return n
	}
	n.State = v.route(c, review)
	n.Shortage, n.NeedSupervisor = review.Shortage, review.NeedSupervisor
	return n
}

// route 先核原人，再分流原登记或重入。撞账号与本人冲突不能仅靠标成新人跳过。
func (v hireLine) route(c hireCounts, review directory.ImportReview) string {
	h := v.match
	if review.VerifyPerson || !v.bound() {
		return "VERIFY"
	}
	if h.Decision == "REHIRE" {
		return "REHIRE"
	}
	if h.Decision == "ORIGINAL" && h.Original != "" && h.Original != h.Registration && h.Verified > 0 {
		return "ORIGINAL"
	}
	return v.verify(c)
}

// verify 真实身份、逐人核实凭据和账号还须在提交事务内重查。
func (v hireLine) verify(c hireCounts) string {
	h, r := v.match, v.row
	if h.Verified > 0 && c.proofs[h.Verified] > 1 {
		return "VERIFY"
	}
	if h.Decision != "NEW" || h.Original != "" || c.subjects[h.Subject] > 1 {
		return "VERIFY"
	}
	// 登录名别名还须按真实账号核对。
	if h.Login != "" && (c.logins[h.Login] > 1 || c.accounts[h.Account] > 1) {
		return "VERIFY"
	}
	if (c.names[arrangement(r)] > 1 || h.Suspect) && h.Verified <= 0 {
		return "VERIFY"
	}
	return ""
}

// bound 登录名为空才允许新开户，已有登录名必须精确匹配已核归属。
func (v hireLine) bound() bool {
	h, f, r := v.match, v.person, v.row.Values
	if h.Subject == "" || h.Subject != f.Subject || h.Registration != f.RegKey || f.RegKey != r["入职登记号"] || f.Company != r["公司"] {
		return false
	}
	if h.Login != r["登录账号"] || h.Verified < 0 {
		return false
	}
	return h.Login == "" && h.Account == 0 || h.Login != "" && h.Account > 0
}
