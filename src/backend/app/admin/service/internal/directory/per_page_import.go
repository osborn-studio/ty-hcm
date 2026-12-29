// 新人导入问题沿用最终问题清单，不能暴露单元格原值。
package directory

import "go-wind-admin/app/admin/service/internal/perfile"

// ImportProblem 物理行列和安全词典文案。
type ImportProblem struct {
	Row     int    // 原表行号
	Column  int    // 原表列号
	Problem string // 问题摘要
	Fix     string // 修正提示
}

// captureProblems 回查原登记的指引也必须在最终版本产生后读取。
func (p *ImportPlan) captureProblems(rows []perfile.Row) {
	if p.Basis.Layout != perfile.HireLayout {
		return
	}
	for _, r := range rows {
		for _, item := range r.Issues {
			cause, fix := p.Basis.Layout.IssueHint(item)
			p.problems = append(p.problems, ImportProblem{r.Line, item.Column, cause, fix})
		}
	}
}

// Problems 仅交付当次已过滤的位置及固定文案。
func (p ImportPlan) Problems() []ImportProblem { return append([]ImportProblem(nil), p.problems...) }
