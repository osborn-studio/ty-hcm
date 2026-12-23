package service

import (
	"context"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// batchRowDataLimit 批量行数据单次受试记录上限(与列表页最大 pageSize 对齐)。
const batchRowDataLimit = 100

// BatchRowData 批量行数据接口:按页受试记录集返回答卷单元格/检测结果/设备文件数(计划 555193 任务 0001)。
func (s *DatTestResultService) BatchRowData(ctx context.Context, req *screeningV1.BatchRowDataRequest) (*screeningV1.BatchRowDataResponse, error) {
	s.log.Infof("【DAT-批量行数据】请求=%s", req.String())
	ids := dedupeUint32(req.GetSubjectIds())
	// 空集直接空响应(前端空页短路的服务端兜底)
	if len(ids) == 0 {
		return &screeningV1.BatchRowDataResponse{}, nil
	}
	if len(ids) > batchRowDataLimit {
		return nil, adminV1.ErrorBadRequest("单次查询数量超出上限(%d)", batchRowDataLimit)
	}
	return s.assembleRowData(ctx, ids)
}

// assembleRowData 三段批量预载(results/answers/文件数)+ 题干索引 → 逐记录组装(禁 N+1)。
func (s *DatTestResultService) assembleRowData(ctx context.Context, ids []uint32) (*screeningV1.BatchRowDataResponse, error) {
	resultsBy, err := s.resultRepo.MapBySubjectIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	answersBy, err := s.answerRepo.MapBySubjectIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	countBy, err := s.deviceRepo.MapCountBySubjectRecords(ctx, ids)
	if err != nil {
		return nil, err
	}
	titles, err := s.buildAnswerTitleIndex(ctx, answersBy)
	if err != nil {
		return nil, err
	}
	resp := &screeningV1.BatchRowDataResponse{}
	// 按请求序组装(前端行序对位)
	for _, id := range ids {
		resp.Items = append(resp.Items, buildSubjectRowData(id, answersBy[id], resultsBy[id], countBy[id], titles))
	}
	return resp, nil
}

// buildAnswerTitleIndex 题干索引构建(实现已抽至 rpt_answer_titles.go 共享,行为不变)。
func (s *DatTestResultService) buildAnswerTitleIndex(ctx context.Context, answersBy map[uint32]*ent.SubjectAnswer) (*answerTitleIndex, error) {
	return buildAnswerTitleIndexWith(ctx, s.queItemRepo, s.problemRepo, answersBy)
}

// buildSubjectRowData 单受试记录行数据组装(答卷单元格 + 检测结果行 + 设备文件数)。
func buildSubjectRowData(id uint32, answer *ent.SubjectAnswer, results []*ent.TestResult, fileCount uint32, titles *answerTitleIndex) *screeningV1.SubjectRowData {
	sid, cnt := id, fileCount
	row := &screeningV1.SubjectRowData{SubjectId: &sid, DeviceFileCount: &cnt}
	// 答卷单元格(无答卷为空)
	if answer != nil {
		for _, r := range parseAnswerRows(answer.AnswersPayload) {
			itemID, title, value := r.ItemID, titles.titleFor(r), r.Value
			// label 选项文案读时解析(SINGLE/MULTIPLE/COMPOSITE;TEXT/IMAGE 空)
			label := resolveCellLabel(r, titles)
			row.Answers = append(row.Answers, &screeningV1.AnswerCell{ItemId: &itemID, Title: &title, Value: &value, Label: &label})
		}
	}
	// 检测结果行(与录入页接口同一序列化)
	for _, res := range results {
		row.Results = append(row.Results, toProtoTestResult(res))
	}
	return row
}

// dedupeUint32 去重保序(剔除 0 值脏参)。
func dedupeUint32(in []uint32) []uint32 {
	seen := make(map[uint32]bool, len(in))
	out := make([]uint32, 0, len(in))
	for _, v := range in {
		if v == 0 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// keysOf 布尔集合导出键集。
func keysOf(m map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
