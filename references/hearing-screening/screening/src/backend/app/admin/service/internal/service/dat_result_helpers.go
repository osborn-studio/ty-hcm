package service

import (
	"context"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/testresult"
)

// timePtrToPb 可空时间 → protobuf Timestamp(nil 透传)。
func timePtrToPb(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// ptaFourFreqPrefixes PTA 四频条目 code 前缀(TST 预置种子实际 code,K-5 已核验:PT_{freq}_{R|L})。
var ptaFourFreqPrefixes = []string{"PT_500_", "PT_1000_", "PT_2000_", "PT_4000_"}

// ptaCodePrefix PTA 条目 code 前缀(展开为 PT_PTA_R / PT_PTA_L)。
const ptaCodePrefix = "PT_PTA_"

// ptaSideOf 判定条目 code 是否为 PTA 四频条目并返回侧别后缀(R/L)。
func ptaSideOf(itemCode string) (string, bool) {
	for _, p := range ptaFourFreqPrefixes {
		if strings.HasPrefix(itemCode, p) {
			side := itemCode[len(p):]
			// 侧别后缀仅 R/L 合法
			if side == "R" || side == "L" {
				return side, true
			}
		}
	}
	return "", false
}

// computePTA 按侧别计算 PTA 四频均值(设计 §4.3):
// 四频全部有值(有效数值展示值且非缺测)→ 均值按 decimals 舍入;任一频缺 → nil(置空)。
func computePTA(results []*ent.TestResult, side string, decimals uint32) *float64 {
	sum, count := 0.0, 0
	// 逐频取展示值
	for _, p := range ptaFourFreqPrefixes {
		code := p + side
		for _, row := range results {
			if row.ItemCode != code {
				continue
			}
			// 缺测或无值即整体置空
			if row.IsMissing || row.ValueNum == nil {
				return nil
			}
			sum += *row.ValueNum
			count++
			break
		}
	}
	// 四频不齐(条目未录)→ 置空
	if count != len(ptaFourFreqPrefixes) {
		return nil
	}
	// 按 PTA 条目 decimals 舍入
	factor := math.Pow10(int(decimals))
	avg := math.Round(sum/float64(count)*factor) / factor
	return &avg
}

// toEntMissingReason proto 缺测原因 → ent 枚举(值名精确对齐;UNSPECIFIED 非法)。
func toEntMissingReason(r screeningV1.MissingReason) (testresult.MissingReason, bool) {
	if r == screeningV1.MissingReason_MISSING_REASON_UNSPECIFIED {
		return "", false
	}
	name, ok := screeningV1.MissingReason_name[int32(r)]
	if !ok {
		return "", false
	}
	return testresult.MissingReason(name), true
}

// validateSaveItem 单条目载荷校验并转 ManualWrite(检测录入校验矩阵,PRD §5.3 规则 2~3):
// COMPUTED 拒收 / 缺测与值互斥+原因必填(OTHER 必填备注) / NUMBER 值域 / ENUM 选项集 / TEXT 长度。
func validateSaveItem(def *ent.TstTestItem, in *screeningV1.SaveResultItem) (data.ManualWrite, error) {
	w := data.ManualWrite{ItemID: def.ID, ItemCode: def.Code}
	// PTA 等系统计算条目拒收人工写
	if string(def.EntryMode) == "COMPUTED" {
		return w, adminV1.ErrorBadRequest("条目[%s]为系统计算,不可录入", def.Name)
	}
	// 缺测路径
	if in.GetIsMissing() {
		return buildMissingWrite(def, in, w)
	}
	// 有值/清空路径按数据类型校验
	return buildValueWrite(def, in, w)
}

// buildMissingWrite 缺测载荷校验(原因必填,OTHER 必填备注 ≤200)。
func buildMissingWrite(def *ent.TstTestItem, in *screeningV1.SaveResultItem, w data.ManualWrite) (data.ManualWrite, error) {
	reason, ok := toEntMissingReason(in.GetMissingReason())
	if !ok {
		return w, adminV1.ErrorBadRequest("条目[%s]缺测原因必填", def.Name)
	}
	note := in.GetMissingNote()
	// OTHER 必填备注
	if reason == testresult.MissingReasonOther && strings.TrimSpace(note) == "" {
		return w, adminV1.ErrorBadRequest("条目[%s]缺测原因为其他时必填备注", def.Name)
	}
	if len([]rune(note)) > 200 {
		return w, adminV1.ErrorBadRequest("条目[%s]缺测备注超限(≤200字)", def.Name)
	}
	w.IsMissing = true
	w.MissingReason = reason
	w.MissingNote = note
	return w, nil
}

// buildValueWrite 值载荷按条目数据类型校验(NUMBER 值域/ENUM 选项集/TEXT 长度;nil=清空放行)。
func buildValueWrite(def *ent.TstTestItem, in *screeningV1.SaveResultItem, w data.ManualWrite) (data.ManualWrite, error) {
	switch string(def.DataType) {
	case "NUMBER":
		return buildNumberWrite(def, in, w)
	case "ENUM":
		return buildEnumWrite(def, in, w)
	case "TEXT":
		return buildTextWrite(def, in, w)
	default:
		return w, adminV1.ErrorBadRequest("条目[%s]数据类型不支持", def.Name)
	}
}

// buildNumberWrite NUMBER 条目:值域 [value_min,value_max] 校验(nil=清空)。
func buildNumberWrite(def *ent.TstTestItem, in *screeningV1.SaveResultItem, w data.ManualWrite) (data.ManualWrite, error) {
	if in.ValueNum == nil {
		return w, nil
	}
	v := in.GetValueNum()
	// 值域校验(条目配置为准)
	if def.ValueMin != nil && v < *def.ValueMin {
		return w, adminV1.ErrorBadRequest("条目[%s]取值低于下限(%v)", def.Name, *def.ValueMin)
	}
	if def.ValueMax != nil && v > *def.ValueMax {
		return w, adminV1.ErrorBadRequest("条目[%s]取值超出上限(%v)", def.Name, *def.ValueMax)
	}
	w.ValueNum = &v
	return w, nil
}

// buildEnumWrite ENUM 条目:选项 value 集合校验(空串=清空放行)。
func buildEnumWrite(def *ent.TstTestItem, in *screeningV1.SaveResultItem, w data.ManualWrite) (data.ManualWrite, error) {
	s := in.GetValueStr()
	if s == "" {
		return w, nil
	}
	// 选项集合比对
	for _, opt := range def.EnumOptions {
		if opt.GetValue() == s {
			w.ValueStr = &s
			return w, nil
		}
	}
	return w, adminV1.ErrorBadRequest("条目[%s]选项取值非法", def.Name)
}

// buildTextWrite TEXT 条目:长度 ≤ text_max_len(空串=清空放行)。
func buildTextWrite(def *ent.TstTestItem, in *screeningV1.SaveResultItem, w data.ManualWrite) (data.ManualWrite, error) {
	s := in.GetValueStr()
	if s == "" {
		return w, nil
	}
	if uint32(len([]rune(s))) > def.TextMaxLen {
		return w, adminV1.ErrorBadRequest("条目[%s]文本超限(≤%d字)", def.Name, def.TextMaxLen)
	}
	w.ValueStr = &s
	return w, nil
}

// applyPTARecompute 触达四频条目的侧别重算 PTA(人工录入与设备回填共用,设计 §4.3)。
// defs=组合全量条目定义;touched=本次触达条目 code;组合未含 PTA 条目自动跳过。
func applyPTARecompute(
	ctx context.Context, tx *ent.Tx, resultRepo *data.TestResultRepo,
	subjectID uint32, activityCode string, tenantID, operator *uint32,
	defs map[uint32]*ent.TstTestItem, touched []string,
) error {
	// 触达侧别去重
	sides := map[string]bool{}
	for _, code := range touched {
		if side, ok := ptaSideOf(code); ok {
			sides[side] = true
		}
	}
	if len(sides) == 0 {
		return nil
	}
	// 写入后的最新结果(同事务读)
	current, err := resultRepo.ListBySubjectInTx(ctx, tx, subjectID)
	if err != nil {
		return adminV1.ErrorInternalServerError("query results failed")
	}
	for side := range sides {
		if err := applyPTASide(ctx, tx, resultRepo, subjectID, activityCode, tenantID, operator, defs, current, side); err != nil {
			return err
		}
	}
	return nil
}

// applyPTASide 单侧 PTA 重算落库(组合内无对应 PTA 条目则跳过)。
func applyPTASide(
	ctx context.Context, tx *ent.Tx, resultRepo *data.TestResultRepo,
	subjectID uint32, activityCode string, tenantID, operator *uint32,
	defs map[uint32]*ent.TstTestItem, current []*ent.TestResult, side string,
) error {
	// 组合内查 PTA 条目定义
	var ptaDef *ent.TstTestItem
	for _, def := range defs {
		if def.Code == ptaCodePrefix+side {
			ptaDef = def
			break
		}
	}
	if ptaDef == nil {
		return nil
	}
	value := computePTA(current, side, ptaDef.Decimals)
	if err := resultRepo.SaveComputedInTx(ctx, tx, subjectID, activityCode, tenantID, operator, ptaDef.ID, ptaDef.Code, value); err != nil {
		return adminV1.ErrorInternalServerError("save pta failed")
	}
	return nil
}

// toProtoTestResult ent 结果行 → proto(手工组装,枚举值名精确对齐)。
func toProtoTestResult(row *ent.TestResult) *screeningV1.TestResult {
	dto := &screeningV1.TestResult{
		Id:           &row.ID,
		SubjectId:    &row.SubjectID,
		ActivityCode: &row.ActivityCode,
		ItemId:       &row.ItemID,
		ItemCode:     &row.ItemCode,
		ValueNum:     row.ValueNum,
		ValueStr:     &row.ValueStr,
		IsMissing:    &row.IsMissing,
		MissingNote:  &row.MissingNote,
		DeviceValueNum: row.DeviceValueNum,
		DeviceValueStr: &row.DeviceValueStr,
		DeviceFileId:   &row.DeviceFileID,
		CreatedBy:      row.CreatedBy,
		UpdatedBy:      row.UpdatedBy,
	}
	// 枚举:缺测原因(可空)
	if string(row.MissingReason) != "" {
		if v, ok := screeningV1.MissingReason_value[string(row.MissingReason)]; ok {
			mr := screeningV1.MissingReason(v)
			dto.MissingReason = &mr
		}
	}
	// 枚举:来源
	if v, ok := screeningV1.ResultSource_value[string(row.Source)]; ok {
		src := screeningV1.ResultSource(v)
		dto.Source = &src
	}
	// 时间戳
	dto.DeviceMeasuredAt = timePtrToPb(row.DeviceMeasuredAt)
	dto.CreatedAt = timePtrToPb(row.CreatedAt)
	dto.UpdatedAt = timePtrToPb(row.UpdatedAt)
	return dto
}
