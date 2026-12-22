// 私有文件的读取、解析和工作簿输出均在锁外执行。
package directory

import (
	"encoding/json"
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
