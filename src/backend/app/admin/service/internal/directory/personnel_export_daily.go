// 新版按人名册沿用读取时的筛选与快照，不改变旧批次的清单格式。
package directory

import (
	"crypto/sha256"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyExport 是受理前的新版查询，字段名与 0012 逐叶键一致。
type DailyExport struct {
	Query  per.DailyQuery // 来自名册首页的原始筛选和快照
	Fields []string       // 明确勾选的列
}

// ExportProjection 由当前登录身份和完整授权重新获取。
type ExportProjection struct {
	label    func([]per.DailyLine) error // 按原编号筛选后才替换成名称
	phones   *dailyPhones                // 仅本事务使用的获权定位，清单只留摘要
	Quota    perstore.ExportQuota        // 外部预览使用锁内校验的自然人和账套
	Basis    RosterBasis                 // 只提供当前获权的工作及字段
	Coverage []string                    // 服务器给出的稳定对象范围标记，不能取自请求
}

// ExportRecheck 由 0012 为每个动作整批复核生成资格；下载还须独立下载权。
type ExportRecheck func(string, per.DailyQuery, []string) (ExportProjection, error)

// FrozenRoster 仅在服务端使用，受理后应与原命令、受控清单一起保存。
type FrozenRoster struct {
	request  DailyExport     // 不复用客户端可变切片
	owner    string          // 账号、账套和原绑定
	coverage []string        // 原获权范围
	marks    []exportRowMark // 按原排序逐行冻结
	created  time.Time       // 最初受理时点
}

// exportRowMark 同一对象和冻结字段分别留摘要，核清全部原行后才能报告值变化。
type exportRowMark struct {
	identity string // 工作、人员和段的稳定标识
	digest   string // 所选列、原文与行标识的摘要
}

// clone 独立冻结列序和筛选，重验只读取原始意图。
func (r DailyExport) clone() DailyExport {
	r.Query.Filters = maps.Clone(r.Query.Filters)
	r.Fields = slices.Clone(r.Fields)
	return r
}

// grant 唯一上游接点，未接入时关闭，不能凭旧快照或文件号办业务。
func (r DailyExport) grant(action string, check ExportRecheck) (ExportProjection, error) {
	if _, err := perfile.DailyColumns(r.Fields); err != nil {
		return ExportProjection{}, roles.ErrInvalid
	}
	if check == nil {
		return ExportProjection{}, roles.ErrForbidden
	}
	// 不把历史授权或原文提供给本次授权判断。
	req := r.clone()
	grant, err := check(action, req.Query, req.Fields)
	if err != nil {
		return ExportProjection{}, err
	}
	if len(grant.Coverage) == 0 || slices.Contains(grant.Coverage, "") {
		return ExportProjection{}, roles.ErrForbidden
	}
	return grant, nil
}

// project 在同一企业锁内重新计算原筛选结果，预览沿用文件限频入口。
func (r DailyExport) project(action string, check ExportRecheck) (ExportProjection, per.DailyList, error) {
	grant, err := r.grant(action, check)
	if err != nil {
		return ExportProjection{}, per.DailyList{}, err
	}
	if action == "PREVIEW" {
		if err = reservePreview(grant.Quota); err != nil {
			return ExportProjection{}, per.DailyList{}, err
		}
	}
	list, token, err := grant.Basis.currentList(r.Query)
	if err != nil {
		return ExportProjection{}, per.DailyList{}, err
	}
	// 发起和预览必须与名册同版，后续两次按原行交集重验。
	if (action == "CREATE" || action == "PREVIEW") && r.Query.Snapshot != token {
		return ExportProjection{}, per.DailyList{}, roles.ErrConflict
	}
	return grant, list, grant.labelLines(list)
}

// Preview 只展示当前查到且获准的公司和工号，绝不返回完整人员行。
func (r DailyExport) Preview(check ExportRecheck) ([][2]string, error) {
	_, list, err := r.project("PREVIEW", check)
	if err != nil {
		return nil, err
	}
	var out [][2]string
	// 禁止用空行暴露没有任一可见项的人员。
	for _, line := range list.Lines {
		fields := line.Work.Display()
		if fields["company"] != "" || fields["staffNo"] != "" {
			out = append(out, [2]string{fields["company"], fields["staffNo"]})
		}
	}
	return out, nil
}

// Freeze 按全部命中行核对所选列，混合权限要先减列或缩范围。
func (r DailyExport) Freeze(now time.Time, check ExportRecheck) (*FrozenRoster, error) {
	if now.IsZero() {
		return nil, roles.ErrInvalid
	}
	grant, list, err := r.project("CREATE", check)
	if err != nil {
		return nil, err
	}
	// 绑定实际查询日，跨日生成不得改查次日的数据。
	f := &FrozenRoster{owner: grant.Basis.Principal, request: r.clone(), created: now, coverage: slices.Clone(grant.Coverage)}
	f.request.Query.Day = list.Day
	f.request.Query.Page, f.request.Query.Snapshot = 0, ""
	return f.freezeMarks(list, grant.phones)
}

// freezeMarks 记录全量命中结果，无分页截取。
func (f *FrozenRoster) freezeMarks(list per.DailyList, phones *dailyPhones) (*FrozenRoster, error) {
	missing := false
	for _, line := range list.Lines {
		mark, _, err := f.mark(line.Work, phones)
		if err == ErrDailyPhoneMissing {
			missing = true
			continue
		}
		if err != nil {
			return nil, err
		}
		f.marks = append(f.marks, mark)
	}
	// 先核全范围，避免无权时披露另一个人的缺号情况。
	if missing {
		return nil, ErrDailyPhoneMissing
	}
	return f, nil
}

// mark 原工作和字段值一起签入行摘要，不能以同名同值的新行替换旧行。
func (f *FrozenRoster) mark(w per.DailyWork, phones *dailyPhones) (exportRowMark, map[string]string, error) {
	values := w.ExportFields()
	id := dailyIdentity(w)
	if phones != nil && slices.Contains(f.request.Fields, "phone") {
		return phones.mark(id, f.request.Fields, values)
	}
	if v, ok := w.Fields["phone"]; ok {
		values["phone"] = v
	}
	selected, err := perfile.DailyValues(f.request.Fields, values)
	if err != nil {
		return exportRowMark{}, nil, roles.ErrForbidden
	}
	// 不把新增授权列写入清单。
	return exportRowMark{identity: id, digest: orgDigest(id, f.request.Fields, selected)}, values, nil
}

// dailyIdentity 同一名册行的授权、原件和重验均按实际人员和工作配对。
func dailyIdentity(w per.DailyWork) string {
	return orgDigest("dailyExport", w.ID, w.Root, w.CompanyID, w.Job, w.Segment)
}

// original 按原范围、原人、原始筛选条件重新核对，任何缺口都拒绝整份。
func (f *FrozenRoster) original(now time.Time, action string, check ExportRecheck) ([]map[string]string, error) {
	if f == nil || now.Before(f.created) || !now.Before(f.created.Add(24*time.Hour)) {
		return nil, roles.ErrConflict
	}
	current, err := f.request.grant(action, check)
	if err != nil {
		return nil, err
	}
	// 使用既有多重集合包含判定，增权不补行。
	if current.Basis.Principal != f.owner || !exportContainsMarks(f.coverage, current.Coverage) {
		return nil, roles.ErrForbidden
	}
	// 按人选代表行之前先取原工作交集，避免增权后新工作挤掉已受理的工作。
	list, _, err := f.originalBasis(current.Basis).currentList(f.request.Query)
	if err != nil {
		return nil, err
	}
	// 按下载日重验原业务日的显示值。
	if err = current.labelLines(list); err != nil {
		return nil, err
	}
	return f.resolve(list, current.phones)
}

// originalBasis 只保留当前仍获权的同人、同公司、同工作、同段，沿用原筛选及后续逐列重验。
func (f *FrozenRoster) originalBasis(b RosterBasis) RosterBasis {
	ids := make(map[string]bool, len(f.marks))
	for _, mark := range f.marks {
		ids[mark.identity] = true
	}
	// 新建切片，不能改变本次授权数据源或后续名册的代表行。
	works := make([]per.DailyWork, 0, len(ids))
	for _, work := range b.Works {
		if ids[dailyIdentity(work)] {
			works = append(works, work)
		}
	}
	b.Works = works
	return b
}

// resolve 全部原工作和所选列仍获权时，内容变化按版本冲突要求重新导出。
func (f *FrozenRoster) resolve(list per.DailyList, phones *dailyPhones) ([]map[string]string, error) {
	visible := make(map[exportRowMark]map[string]string, len(list.Lines))
	authorized := make(map[string]bool, len(list.Lines))
	for _, line := range list.Lines {
		mark, values, err := f.mark(line.Work, phones)
		if err == nil {
			authorized[mark.identity] = true
			visible[mark] = values
		}
	}
	// 原工作缺失和缺列统一拒取，先检查整份，防止用较早行的冲突探测后续撤权。
	for _, mark := range f.marks {
		if !authorized[mark.identity] {
			if phones != nil {
				return nil, ErrDailyPhoneScope
			}
			return nil, roles.ErrForbidden
		}
	}
	return f.unchanged(visible)
}

// unchanged 严格沿用原行序及原列，不把新增获权行写进旧文件。
func (f *FrozenRoster) unchanged(visible map[exportRowMark]map[string]string) ([]map[string]string, error) {
	rows := make([]map[string]string, len(f.marks))
	for i, mark := range f.marks {
		if visible[mark] == nil {
			return nil, roles.ErrConflict
		}
		rows[i] = visible[mark]
	}
	return rows, nil
}

// DailyFile 只描述一次成功生成的受控文件，不为旧批次补造原始依据。
type DailyFile struct {
	source    *FrozenRoster // 原冻结信息
	raw       []byte        // 仅在已授权的内存阶段持有
	digest    [32]byte      // 文件完整性校验
	generated time.Time     // 生成时刻
}

// Generate 重验后才生成文本文件，任何一步失败均没有可下载结果。
func (f *FrozenRoster) Generate(now time.Time, check ExportRecheck) (*DailyFile, error) {
	rows, err := f.original(now, "GENERATE", check)
	if err != nil {
		return nil, err
	}
	raw, err := perfile.DailyWorkbook(f.request.Fields, rows)
	if err != nil {
		return nil, err
	}
	return &DailyFile{source: f, raw: raw, digest: sha256.Sum256(raw), generated: now}, nil
}
