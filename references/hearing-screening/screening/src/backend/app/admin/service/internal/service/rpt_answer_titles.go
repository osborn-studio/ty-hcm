package service

import (
	"context"
	"fmt"

	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 本文件为答卷题干索引的共享实现(计划 805779 任务 0005):
// 自 dat_row_data.go 原样抽出为包级函数,DAT 行数据与 RPT 报告汇总共用(GLOBAL 复用红线),
// 解析链行为不变:条目 override 题干 → 问题库题干 → "题目{problemId}"。

// answerTitleIndex 答卷题干索引(条目 override 链 + 问题库兜底;非当前问卷答卷亦可解析)。
type answerTitleIndex struct {
	byItem    map[uint32]string                   // 挂载条目 ID → 已解析题干
	byProblem map[uint32]string                   // 问题库 ID → 题干(条目已删兜底)
	problems  map[uint32]*questionnaireV1.Problem // 问题库 ID → 完整 Problem(含 options/config/question_type;label 解析用,零额外查询)
}

// titleFor 单元格题干解析链:条目题干 → 问题库题干 → "题目{problemId}"。
func (t *answerTitleIndex) titleFor(row answerPayloadRow) string {
	if s, ok := t.byItem[row.ItemID]; ok && s != "" {
		return s
	}
	if s, ok := t.byProblem[row.ProblemID]; ok && s != "" {
		return s
	}
	return fmt.Sprintf("题目%d", row.ProblemID)
}

// buildAnswerTitleIndexWith 按答卷涉及问卷批量载入条目与问题库题干(两次 IN 批量,禁 N+1)。
func buildAnswerTitleIndexWith(
	ctx context.Context,
	queItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	answersBy map[uint32]*ent.SubjectAnswer,
) (*answerTitleIndex, error) {
	qidSet := map[uint32]bool{}
	problemSet := map[uint32]bool{}
	// 收集答卷问卷 ID 与 payload 内问题 ID(条目已删兜底)
	for _, ans := range answersBy {
		qidSet[ans.QuestionnaireID] = true
		for _, row := range parseAnswerRows(ans.AnswersPayload) {
			if row.ProblemID != 0 {
				problemSet[row.ProblemID] = true
			}
		}
	}
	items, err := queItemRepo.ListByQuestionnaireIDs(ctx, keysOf(qidSet))
	if err != nil {
		return nil, err
	}
	idx := &answerTitleIndex{byItem: map[uint32]string{}, byProblem: map[uint32]string{}, problems: map[uint32]*questionnaireV1.Problem{}}
	// 条目 override 题干先入索引,问题 ID 并入待查集
	for _, it := range items {
		idx.byItem[it.GetId()] = it.GetOverrideTitle()
		problemSet[it.GetProblemId()] = true
	}
	if err = fillProblemTitlesWith(ctx, problemRepo, idx, items, keysOf(problemSet)); err != nil {
		return nil, err
	}
	return idx, nil
}

// fillProblemTitlesWith 问题库题干批量载入并回填 override 缺省的条目题干。
func fillProblemTitlesWith(
	ctx context.Context,
	problemRepo *data.ProblemRepo,
	idx *answerTitleIndex,
	items []*questionnaireV1.QuestionnaireItem,
	problemIDs []uint32,
) error {
	// 空集短路(ProblemRepo.GetByIDs 空参报错)
	if len(problemIDs) == 0 {
		return nil
	}
	problems, err := problemRepo.GetByIDs(ctx, problemIDs)
	if err != nil {
		return err
	}
	for _, p := range problems {
		// 完整 Problem 存索引(label 解析用 options/config/question_type;复用 GetByIDs 已加载数据,零额外查询)
		idx.problems[p.GetId()] = p
		idx.byProblem[p.GetId()] = p.GetTitle()
	}
	// override 缺省的条目回填问题库题干
	for _, it := range items {
		if idx.byItem[it.GetId()] == "" {
			idx.byItem[it.GetId()] = idx.byProblem[it.GetProblemId()]
		}
	}
	return nil
}
