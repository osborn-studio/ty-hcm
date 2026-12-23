package service

import (
	"context"
	"fmt"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// DatColumnAssembler 九分组列结构装配器(计划 555193 任务 0001):
// 列表 ListColumns 与导出 xlsx 共用同一装配逻辑,杜绝两处列结构漂移(PRD §5.4 规则 1"导出列与列表一致")。
type DatColumnAssembler struct {
	subjectRepo   *data.SubjectRepo
	comboItemRepo *data.TstTestComboItemRepo
	itemRepo      *data.TstTestItemRepo
	typeRepo      *data.TstTestTypeRepo
	queItemRepo   *data.QuestionnaireItemRepo
	problemRepo   *data.ProblemRepo
	activityRepo  *data.ActivityRepo
}

// NewDatColumnAssembler 构造列结构装配器(构造函数豁免 ≤4 参数红线,对齐 QUE/TST 决策)。
func NewDatColumnAssembler(
	subjectRepo *data.SubjectRepo,
	comboItemRepo *data.TstTestComboItemRepo,
	itemRepo *data.TstTestItemRepo,
	typeRepo *data.TstTestTypeRepo,
	queItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	activityRepo *data.ActivityRepo,
) *DatColumnAssembler {
	return &DatColumnAssembler{
		subjectRepo:   subjectRepo,
		comboItemRepo: comboItemRepo,
		itemRepo:      itemRepo,
		typeRepo:      typeRepo,
		queItemRepo:   queItemRepo,
		problemRepo:   problemRepo,
		activityRepo:  activityRepo,
	}
}

// BuildColumns 组装九分组列结构:问卷列(当前绑定问卷) + 检测列(绑定组合条目按预置类型归组)。
func (a *DatColumnAssembler) BuildColumns(ctx context.Context, activityCode string) (*exportColumns, error) {
	queCols, err := a.buildQueColumns(ctx, activityCode)
	if err != nil {
		return nil, err
	}
	testItems, typeCodeByID, err := a.buildTestColumns(ctx, activityCode)
	if err != nil {
		return nil, err
	}
	return buildExportColumns(queCols, testItems, typeCodeByID), nil
}

// buildQueColumns 问卷动态列:活动绑定问卷优先(ACT 真数据源,dev 合流后替代 survey.yaml mock),库内最新签到问卷兜底(D-7);题干 override 优先。
func (a *DatColumnAssembler) buildQueColumns(ctx context.Context, activityCode string) ([]queColumn, error) {
	qid := uint32(0)
	// 活动装饰优先:按 code 查 ACT 活动取绑定问卷
	acts, err := a.activityRepo.MapByCodes(ctx, []string{activityCode})
	if err != nil {
		return nil, err
	}
	if act := acts[activityCode]; act != nil {
		qid = derefU32(act.QuestionnaireID)
	}
	if qid == 0 {
		latest, err := a.subjectRepo.LatestQuestionnaireIDByActivity(ctx, activityCode)
		if err != nil {
			return nil, err
		}
		qid = latest
	}
	// 无问卷(空场次):问卷列为空
	if qid == 0 {
		return nil, nil
	}
	items, err := a.queItemRepo.ListByQuestionnaireID(ctx, qid)
	if err != nil {
		return nil, err
	}
	return a.resolveQueTitles(ctx, items)
}

// resolveQueTitles 题干解析:override 优先,缺省取问题库题干,兜底"题目{problemId}"。
func (a *DatColumnAssembler) resolveQueTitles(ctx context.Context, items []*questionnaireV1.QuestionnaireItem) ([]queColumn, error) {
	problemIDs := make([]uint32, 0, len(items))
	for _, it := range items {
		problemIDs = append(problemIDs, it.GetProblemId())
	}
	titleByProblem, err := a.problemTitles(ctx, problemIDs)
	if err != nil {
		return nil, err
	}
	cols := make([]queColumn, 0, len(items))
	for _, it := range items {
		title := it.GetOverrideTitle()
		if title == "" {
			title = titleByProblem[it.GetProblemId()]
		}
		if title == "" {
			title = fmt.Sprintf("题目%d", it.GetProblemId())
		}
		cols = append(cols, queColumn{ItemID: it.GetId(), Title: title})
	}
	// 顺序沿仓储返回的挂载序(ListByQuestionnaireID 已按 sort_order)
	return cols, nil
}

// problemTitles 批量取问题库题干(空入参短路,ProblemRepo.GetByIDs 空参报错)。
func (a *DatColumnAssembler) problemTitles(ctx context.Context, problemIDs []uint32) (map[uint32]string, error) {
	if len(problemIDs) == 0 {
		return map[uint32]string{}, nil
	}
	problems, err := a.problemRepo.GetByIDs(ctx, problemIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uint32]string, len(problems))
	for _, p := range problems {
		out[p.GetId()] = p.GetTitle()
	}
	return out, nil
}

// buildTestColumns 检测动态列:绑定组合条目(组合序)+ 预置类型 id→code 映射。
func (a *DatColumnAssembler) buildTestColumns(ctx context.Context, activityCode string) ([]*ent.TstTestItem, map[uint32]string, error) {
	// 切源:从 ACT 活动读 test_combo_id(未关联/未配组合→检测列空)
	act, err := a.activityRepo.GetByCodeOrNil(ctx, activityCode)
	if err != nil {
		return nil, nil, err
	}
	// 未关联活动或未配组合:检测列为空(仅固定组)
	if act == nil || act.TestComboID == nil {
		return nil, map[uint32]string{}, nil
	}
	mounts, err := a.comboItemRepo.ListByComboID(ctx, *act.TestComboID)
	if err != nil {
		return nil, nil, adminV1.ErrorInternalServerError("query combo items failed")
	}
	ids := make([]uint32, 0, len(mounts))
	for _, m := range mounts {
		ids = append(ids, m.TestItemID)
	}
	items, err := a.itemRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, nil, adminV1.ErrorInternalServerError("query test items failed")
	}
	typeCodeByID, err := a.presetTypeCodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	return orderItemsByMounts(items, ids), typeCodeByID, nil
}

// orderItemsByMounts 条目按组合挂载序排列(GetByIDs 不保序)。
func orderItemsByMounts(items []*ent.TstTestItem, orderedIDs []uint32) []*ent.TstTestItem {
	byID := make(map[uint32]*ent.TstTestItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	ordered := make([]*ent.TstTestItem, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		if it, ok := byID[id]; ok {
			ordered = append(ordered, it)
		}
	}
	return ordered
}

// presetTypeCodes 预置测试类型 id→code(归组用;缺失类型归"其他检测")。
func (a *DatColumnAssembler) presetTypeCodes(ctx context.Context) (map[uint32]string, error) {
	types, err := a.typeRepo.GetByCodes(ctx, []string{"EAR_EXAM", "PURE_TONE", "SPEECH", "OAE_IMPEDANCE"})
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("query test types failed")
	}
	out := make(map[uint32]string, len(types))
	for _, t := range types {
		out[t.ID] = t.Code
	}
	return out, nil
}

// baseInfoKeys 基础信息组取值键(与 baseInfoHeaders 平行,camelCase 契约字段名)。
var baseInfoKeys = []string{"subjectNo", "name", "age", "gender", "phone", "acceptFollowUp", "screenedAt"}

// ListColumns 九分组列结构接口(列表动态表头;与导出同源装配)。
func (s *DatSubjectService) ListColumns(ctx context.Context, req *screeningV1.ListColumnsRequest) (*screeningV1.ListColumnsResponse, error) {
	s.log.Infof("【DAT-列结构】请求=%s", req.String())
	if req == nil || req.GetActivityCode() == "" {
		return nil, adminV1.ErrorBadRequest("场次参数必填")
	}
	// 场次 6 个月窗口校验(与列表同口径)
	if err := assertSessionWindow(ctx, s.subjectRepo, req.GetActivityCode()); err != nil {
		return nil, err
	}
	cols, err := s.columnAssembler.BuildColumns(ctx, req.GetActivityCode())
	if err != nil {
		return nil, err
	}
	return toProtoColumns(cols), nil
}

// toProtoColumns 装配结构 → 契约响应(groups 带取值键 + 动态列锚点)。
func toProtoColumns(cols *exportColumns) *screeningV1.ListColumnsResponse {
	resp := &screeningV1.ListColumnsResponse{}
	keysByGroup := buildGroupKeys(cols)
	for _, g := range cols.Groups {
		resp.Groups = append(resp.Groups, toProtoColumnGroup(g, keysByGroup[g.Name]))
	}
	for _, qc := range cols.QueItems {
		id, title := qc.ItemID, qc.Title
		resp.QueItems = append(resp.QueItems, &screeningV1.QueColumnInfo{ItemId: &id, Title: &title})
	}
	for i, it := range cols.TestItems {
		id, code, name, group := it.ID, it.Code, it.Name, cols.TestGroups[i]
		resp.TestItems = append(resp.TestItems, &screeningV1.TestColumnInfo{ItemId: &id, ItemCode: &code, Name: &name, GroupName: &group})
	}
	return resp
}

// buildGroupKeys 逐分组生成取值键序列(与 Groups.Headers 平行对位)。
func buildGroupKeys(cols *exportColumns) map[string][]string {
	out := map[string][]string{"基础信息": baseInfoKeys}
	queKeys, testKeys := splitTestKeys(cols)
	out["问卷"] = queKeys
	for group, keys := range testKeys {
		out[group] = keys
	}
	// 占位组:空键(数据恒"—")
	for _, g := range placeholderGroups {
		out[g.Name] = make([]string, len(g.Headers))
	}
	return out
}

// splitTestKeys 动态列取值键:问卷组=问卷题目 q_ 键+耳科条目 t_ 键(附录 5.3 归组);其余检测组按归组聚合 t_ 键。
func splitTestKeys(cols *exportColumns) ([]string, map[string][]string) {
	queKeys := make([]string, 0, len(cols.QueItems)+4)
	for _, qc := range cols.QueItems {
		queKeys = append(queKeys, fmt.Sprintf("q_%d", qc.ItemID))
	}
	byGroup := map[string][]string{}
	for i, it := range cols.TestItems {
		key := fmt.Sprintf("t_%d", it.ID)
		// 耳科条目归问卷组
		if cols.TestGroups[i] == "问卷" {
			queKeys = append(queKeys, key)
			continue
		}
		byGroup[cols.TestGroups[i]] = append(byGroup[cols.TestGroups[i]], key)
	}
	return queKeys, byGroup
}

// toProtoColumnGroup 单分组映射(键与列头一一对位,键缺失兜底空串)。
func toProtoColumnGroup(g exportGroup, keys []string) *screeningV1.ColumnGroup {
	name := g.Name
	pg := &screeningV1.ColumnGroup{Name: &name}
	for i := range g.Headers {
		key := ""
		if i < len(keys) {
			key = keys[i]
		}
		k, title := key, g.Headers[i]
		pg.Headers = append(pg.Headers, &screeningV1.ColumnHeader{Key: &k, Title: &title})
	}
	return pg
}
