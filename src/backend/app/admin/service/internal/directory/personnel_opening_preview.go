// 图 35 的人数按证件分组，文件问题按原始物理行定位。
package directory

import (
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// openingSheet 只在本次锁内保存已核表和按人索引。
type openingSheet struct {
	*openingSession                        // 原授权会话
	sheet           perfile.Sheet          // 原表，保留列顺序
	people          [][]perfile.Row        // 首行顺序
	fields          perstore.FieldVersions // 公司及门店的当前资料权限
	stores          map[string]int64       // 当前可提交的门店
	report          *api.OpeningReply      // 人数和行级问题
	names           map[string]int         // 同名人员首次出现的原行
}

// newSheet 读取本次新交的名单并核对证件号码。末位字母统一过的，后面的比对和封存都用重新生成的工作簿。
func (x *openingSession) newSheet() (perfile.Sheet, []perfile.Row, error) {
	sheets, err := perfile.ReadWorkbook(x.in.Content)
	// 没有可定位的表头或行时拒绝整个文件。
	if err != nil || len(sheets) != 1 {
		return perfile.Sheet{}, nil, roles.ErrInvalid
	}
	rows, changed, err := perfile.OpeningLayout.CheckNew(sheets[0])
	if err != nil || len(rows) == 0 {
		return perfile.Sheet{}, nil, roles.ErrInvalid
	}
	if changed {
		x.original, err = perfile.Workbook(sheets)
	}
	return sheets[0], rows, err
}

// content 本次办理使用的原件，没有重新生成过的就是上传内容。
func (x *openingSession) content() []byte {
	if x.original != nil {
		return x.original
	}
	return x.in.Content
}

// readOpening 人组与模板均由服务端核实，不能交由客户端裁行。
func (x *openingSession) readOpening() (*openingSheet, error) {
	sheet, rows, err := x.newSheet()
	if err != nil {
		return nil, err
	}
	// 页面与提交都按同一批次重建分组。
	s := &openingSheet{openingSession: x, sheet: sheet, report: &api.OpeningReply{State: "ELIGIBLE"}, names: map[string]int{}}
	s.stores = x.access.openingStores("enroll_submit")
	if len(s.stores) == 0 {
		return nil, roles.ErrForbidden
	}
	return s, s.index(rows)
}

// index 证件缺失的错误行各自单列，不能凭姓名合并。
func (s *openingSheet) index(rows []perfile.Row) error {
	byID := map[[2]string]int{}
	var companies []string
	// 冲突和格式问题已经由核准模板标在每个物理行上。
	for _, r := range rows {
		v := r.Values
		key := [2]string{per.DocumentKind(v["证件类型"]), v["证件号码"]}
		i, ok := byID[key]
		if !ok || key[0] == "" || key[1] == "" {
			i = len(s.people)
			byID[key] = i
			s.people = append(s.people, nil)
			// 只冻结组内序号，不保留可反查姓名的摘要。
			if s.names[v["姓名"]] == 0 {
				s.names[v["姓名"]] = r.Line
			}
		}
		s.people[i] = append(s.people[i], r)
		companies = append(companies, v["公司"])
	}
	// 统一读取本批的矩阵版。
	var err error
	s.fields, err = perstore.LoadFieldVersions(s.ctx, s.Tx.Client(), s.lookup.Tenant, companies)
	return err
}

// reportOpening 先验当前模板与获权对象，再交付可以送核的完整组。
func (x *openingSession) reportOpening() (*api.OpeningReply, error) {
	s, err := x.checkedSheet()
	if err != nil {
		return nil, err
	}
	if s.report.Invalid != 0 || len(s.people) > 1 {
		return s.report, nil
	}
	// 保留原有单人凭据和全范围授权。
	if err = x.prepareOpening(x.content()); err != nil {
		return s.singleFailure(err)
	}
	s.report.Snapshot = x.frozen.Facts
	return s.report, nil
}

// singleFailure 原号、现档或核准政策冲突给出固定提示，其余错误原样封闭。
func (s *openingSheet) singleFailure(err error) (*api.OpeningReply, error) {
	if err != roles.ErrConflict {
		return nil, err
	}
	s.issue(s.people[0][0], "原号、人员资料或公司配置冲突", "核对原工号及现有资料，检查岗位和核算配置")
	s.report.State, s.report.Eligible, s.report.Invalid = "INVALID", 0, 1
	s.report.Snapshot, s.report.EligibleRows = "", nil
	return s.report, nil
}

// inspect 总数和可录入数按人，单个人任一行错误都不能部分受理。
func (s *openingSheet) inspect(t perstore.ImportTemplateRef) error {
	checks, err := s.openingChecks(t)
	if err != nil {
		return err
	}
	out := s.report
	out.Total = uint32(len(s.people))
	// 成功的人组只返回首行，不回传原单其他字段。
	for _, rows := range s.people {
		if s.clean(rows, checks) {
			out.EligibleRows = append(out.EligibleRows, uint32(rows[0].Line))
		}
	}
	out.Eligible = uint32(len(out.EligibleRows))
	out.Invalid = out.Total - out.Eligible
	if out.Eligible == 0 {
		out.State = "INVALID"
		return nil
	}
	// 版本包含核准模板、操作者、整份文件和可受理范围。
	out.Snapshot = orgDigest(s.lookup.Tenant, s.lookup.Book, s.binding, s.store, t, s.in.RequestId, s.in.Content, out.EligibleRows, checks.version)
	return nil
}

// clean 共用字段复用送核比对，编制只扣掉同一预检内完整无误的人组。
func (s *openingSheet) clean(rows []perfile.Row, checks *openingChecks) bool {
	start := len(s.report.Issues)
	s.row = rows[0]
	for _, r := range rows {
		// 模板、跨公司一致性和业务问题相互独立。
		s.checkLine(r, checks)
	}
	if len(s.report.Issues) != start {
		return false
	}
	// 本次试算不产生预占。
	for _, r := range rows {
		checks.take(r)
	}
	return true
}

// checkLine 所有提示都保留原表行号。
func (s *openingSheet) checkLine(r perfile.Row, checks *openingChecks) {
	for _, issue := range r.Issues {
		problem, fix := perfile.OpeningHint(issue)
		s.issue(r, problem, fix)
	}
	if !s.sameProfile(r.Values) {
		s.issue(r, "同一人的共用资料不一致", "核对各公司的姓名、手机、证件和银行卡")
	}
	if len(r.Issues) == 0 {
		s.inspectRow(r, checks)
	}
}

// issue 姓名独立受权，不复制错误原值。
func (s *openingSheet) issue(r perfile.Row, problem, fix string) {
	issue := &api.OpeningIssue{Row: uint32(r.Line), Problem: problem, Fix: fix}
	org := s.stores[r.Values["门店"]]
	v, ok := s.fields.Resolve(r.Values["公司"], org)
	// 无资料权时保留原始行号，不显示姓名。
	if ok && org > 0 && v.Matrix.Allows("handle", "name", false) {
		issue.Name = proto.String(r.Values["姓名"])
	}
	s.report.Issues = append(s.report.Issues, issue)
}

// selectOpening 多人文件按首行重算合格范围，只封存该人的工作簿。
func (x *openingSession) selectOpening() error {
	s, err := x.checkedSheet()
	if err != nil {
		return err
	}
	if !slices.Contains(s.report.EligibleRows, x.in.FirstRow) {
		return roles.ErrConflict
	}
	// 单人文件可直接沿用原预检的个人凭据。
	if len(s.people) == 1 {
		return x.prepareSingle()
	}
	if s.report.Snapshot != x.in.Snapshot {
		return roles.ErrConflict
	}
	// 已匹配的首行只对应一个人组。
	for _, rows := range s.people {
		if uint32(rows[0].Line) == x.in.FirstRow {
			return s.selectPerson(rows)
		}
	}
	return roles.ErrInvalid
}

// selectPerson 只在核准原表通过数字、文本和重复校验后切分。
func (s *openingSheet) selectPerson(rows []perfile.Row) error {
	part := perfile.Sheet{Name: s.sheet.Name, Rows: [][]string{s.sheet.Rows[0]}}
	for _, r := range rows {
		part.Rows = append(part.Rows, s.sheet.Rows[r.Line-1])
	}
	raw, err := perfile.Workbook([]perfile.Sheet{part})
	if err != nil {
		return err
	}
	// 正式送核与独立回读均使用相同人组文件。
	s.original = raw
	s.frozen.Batch = s.report.Snapshot
	s.frozen.NameGroup = s.names[rows[0].Values["姓名"]]
	return s.prepareOpening(raw)
}

// openingAttempt 每个人组独立防重，原文件请求号不因选组而改变。
func (x *openingSession) openingAttempt() string {
	// 第一人总从物理第二行开始，与兼容单人入口沿用相同的命令尝试号。
	if x.in.FirstRow == 0 || x.in.FirstRow == 2 {
		return x.in.RequestId
	}
	return orgDigest("opening-row", x.in.RequestId, fmt.Sprint(x.in.FirstRow))
}

// checkedSheet 预检和选组必须使用同一份核准表头和问题判定。
func (x *openingSession) checkedSheet() (*openingSheet, error) {
	s, err := x.readOpening()
	if err != nil {
		return nil, err
	}
	t, err := perstore.LoadImportTemplate(x.ctx, x.Tx.Client(), x.lookup, perfile.OpeningLayout)
	if err != nil {
		return nil, err
	}
	// 整批校验不写业务单据。
	if err = s.inspect(t); err != nil {
		return nil, err
	}
	return s, nil
}
