// 私有文件的读取、解析和工作簿输出均在锁外执行。
package directory

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// process 依赖读取失败时保留待核状态，业务格式错误则由完成事务明确拒绝。
func (j *importRun) process() error {
	rows, err := j.parseGroups()
	if err != nil || rows == nil {
		return err
	}
	return j.output(rows)
}

// parseGroups 确认和预检使用完全相同的流程，解析时不持企业锁。
func (j *importRun) parseGroups() ([]perfile.Row, error) {
	plan, err := j.plan()
	if err != nil {
		return nil, err
	}
	raw, err := j.file.Bytes()
	if err != nil {
		return nil, err
	}
	// 正式确认和预检都核对同一份原始字节。
	rows, err := plan.Check(raw)
	if err != nil {
		return nil, nil
	}
	j.groups, j.mode = perfile.Bundle(plan.Source, rows), plan.Mode
	return rows, nil
}

// output 按错误行数汇总，报告内仍逐一保留多列错误。
func (j *importRun) output(rows []perfile.Row) error {
	j.stats = importStats{Version: 1, Count: uint32(len(rows))}
	for _, r := range rows {
		if len(r.Issues) > 0 {
			j.stats.Errors++
		}
	}
	data, err := perfile.Report(rows)
	// 错误报告使用与名册相同的文本保护。
	if err != nil {
		return nil
	}
	j.report, err = perstore.StageImport("xlsx", data)
	return err
}

// plan 同时核对元数据和实际文件的摘要。
func (j *importRun) plan() (importPlan, error) {
	var p importPlan
	data, err := perstore.ImportCriteria(j.cfg.Meta, j.cfg.MetaSum)
	if err != nil {
		return p, err
	}
	if json.Unmarshal(data, &p) != nil || orgDigest(p) != j.digest || p.Raw != j.file.Digest || p.Format != j.file.Extension ||
		p.Template != perfile.Version || p.Template != j.cfg.Template || p.Request != j.request || p.Object != j.id {
		return p, roles.ErrConflict
	}
	return p, nil
}

// ImportPreflight 使用上传根及核准模板提供的服务端事实，不能由客户端自报。
type ImportPreflight struct {
	Layout   perfile.ImportLayout // 核准模板和列版本
	Revision string               // 校验规则版本
	Scope    string               // 本次身份及获权范围摘要
	First    time.Time            // 根上传的首次接收时点
	Digest   [32]byte             // 全件验签后的预期摘要
}

// ImportReview 由批量读取的字段授权、登记归属、公司岗位、账号和资料核验产生。
type ImportReview struct {
	RegistrationID int64 // 当前经办、模板和公司均匹配的预发登记主键
	Checked        bool  // 0012 整行核权和业务依据均通过
	VerifyPerson   bool  // 存疑登记或同名同安排，须先核实
	NeedSupervisor bool  // 送审前须指定上级
	Shortage       bool  // 新人只提醒，启用名单不可写
	// 已知未通过的列和原因，只来自本次模板
	Problems []perfile.Issue
}

// CheckedImport 仅在受控内存使用，原文和报告交由上传方加密、继承原截止。
type CheckedImport struct {
	Rows    []perfile.Row        // 物理位置及问题
	Reviews map[int]ImportReview // 逐行待补项
	Report  []byte               // 只含受控位置、原因和改法的工作簿
}

// ImportReviewer 整批核对，无写入能力；未给出结论的行一律拒绝。
type ImportReviewer func([]perfile.Row) (map[int]ImportReview, error)

// Parse 在锁外验证文件，核对过程中不发单、不开户、不延长首次上传期限。
func (p ImportPreflight) Parse(raw []byte, now time.Time, review ImportReviewer) (CheckedImport, error) {
	if p.First.IsZero() || now.Before(p.First) || !now.Before(p.First.Add(24*time.Hour)) {
		return CheckedImport{}, roles.ErrConflict
	}
	// 校验真实字节之后才向业务层提交已解析行。
	if review == nil || p.Scope == "" || p.Revision == "" || len(raw) > perfile.MaxFile || sha256.Sum256(raw) != p.Digest {
		return CheckedImport{}, roles.ErrInvalid
	}
	rows, err := p.Layout.Check(raw)
	if issue, ok := err.(interface{ Report() []byte }); ok {
		return CheckedImport{Report: issue.Report()}, roles.ErrInvalid
	}
	if err != nil {
		return CheckedImport{}, roles.ErrInvalid
	}
	// 核权由 0012 统一提供，登记与账号由 0023 批量核实。
	copyRows := perfile.CloneRows(rows)
	reviews, err := review(copyRows)
	if err != nil {
		return CheckedImport{}, err
	}
	p.hireGuidance(rows, copyRows)
	return p.checked(rows, maps.Clone(reviews), nil)
}

// hireGuidance 核验器只可为无格式问题的新人追加查原单、返聘或核实指引。
func (p ImportPreflight) hireGuidance(rows, checked []perfile.Row) {
	// 启用名单没有新人登记，原件格式问题也不能被核验器覆盖。
	if p.Layout != perfile.HireLayout {
		return
	}
	for i, r := range checked {
		if rows[i].Line != r.Line || len(rows[i].Issues) != 0 || len(r.Issues) != 1 {
			continue
		}
		// 列和改法由模板固定，核验服务不提供任意文案。
		switch code := r.Issues[0].Code; code {
		case "VERIFY", "ORIGINAL", "REHIRE":
			rows[i].Issues = []perfile.Issue{{Column: 1, Code: code}}
		}
	}
}

// appendColumns 同一列已有问题时不再重复，例如没填公司只提示补齐。
func appendColumns(issues, more []perfile.Issue) []perfile.Issue {
	out := slices.Clone(issues)
	for _, v := range more {
		if !slices.ContainsFunc(out, func(x perfile.Issue) bool { return x.Column == v.Column }) {
			out = append(out, v)
		}
	}
	return out
}

// checked 同一行可以有多列问题，提示不允许夹带业务值。
func (p ImportPreflight) checked(rows []perfile.Row, reviews map[int]ImportReview, columns map[int]int) (CheckedImport, error) {
	for i, row := range rows {
		v := reviews[row.Line]
		switch {
		case !v.Checked && len(v.Problems) > 0:
			rows[i].Issues = appendColumns(row.Issues, v.Problems)
		case !v.Checked:
			rows[i].Issues = append(row.Issues, perfile.Issue{Column: max(1, columns[row.Line]), Code: "SCOPE"})
		case v.VerifyPerson:
			rows[i].Issues = append(row.Issues, perfile.Issue{Column: 1, Code: "VERIFY"})
		case v.Shortage && p.Layout == perfile.OpeningLayout:
			rows[i].Issues = append(row.Issues, perfile.Issue{Column: 19, Code: "CAPACITY"})
		}
	}
	// 报告生成失败不得发布可受理的部分结果。
	report, err := p.Layout.Report(rows)
	if err != nil {
		return CheckedImport{}, err
	}
	return CheckedImport{Rows: rows, Reviews: reviews, Report: report}, nil
}
