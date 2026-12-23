package service

import (
	"context"
	"fmt"

	"github.com/tx7do/go-utils/trans"

	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	appViewer "go-wind-admin/pkg/entgo/viewer"
)

// 预置组合模板名(PRD §5.7)。
const tstPresetComboName = "标准听筛组合"

// tstPresetSide 预置条目侧别展开(右耳先于左耳,PRD §5.7)。
var tstPresetSides = []struct {
	suffix string
	label  string
	side   hearingtestV1.Side
	mapKey string
}{
	{"R", "右耳", hearingtestV1.Side_RIGHT, "right"},
	{"L", "左耳", hearingtestV1.Side_LEFT, "left"},
}

// tstPresetItemSpec 预置条目定义(逐侧展开前的单侧模板)。
type tstPresetItemSpec struct {
	typeCode   string
	codeBase   string // 展开为 {codeBase}_{R/L}
	nameBase   string // 展开为 {侧别}{nameBase}
	dataType   hearingtestV1.DataType
	entryMode  hearingtestV1.EntryMode
	unit       string
	valueMin   *float64
	valueMax   *float64
	decimals   uint32
	textMaxLen uint32
	options    []*hearingtestV1.TestItemOption
	mappingFmt string // 含 %s 侧别占位的映射 JSON;空=无映射
}

// f 浮点常量便捷指针。
func f(v float64) *float64 { return &v }

// popt 预置枚举选项便捷构造。
func popt(label, value string) *hearingtestV1.TestItemOption {
	return &hearingtestV1.TestItemOption{Label: trans.Ptr(label), Value: trans.Ptr(value)}
}

// tstPresetTypes 四个预置测试类型(PRD §5.7)。
var tstPresetTypes = []struct {
	code, name string
	sortOrder  uint32
}{
	{"EAR_EXAM", "耳科检查", 10},
	{"PURE_TONE", "纯音测听", 20},
	{"SPEECH", "言语测试", 30},
	{"OAE_IMPEDANCE", "OAE+阻抗", 40},
}

// tonePresetMapping 纯音听阈 TYPED 映射模板(side/freq 占位)。
func tonePresetMapping(side string, freq int) string {
	return fmt.Sprintf(`{"nsPrefix":"aud200","source":"TYPED","typed":{"metric":"toneThr","side":"%s","conduction":"air","selector":{"freqHz":%d},"valueKey":"thresholdDb"}}`, side, freq)
}

// impPresetMapping 鼓室图 TYPED 映射模板(side/valueKey 占位;侧别键待 CT-03 真机样本,预览 hit=false 属预期)。
func impPresetMapping(side, valueKey string) string {
	return fmt.Sprintf(`{"nsPrefix":"impedance100","source":"TYPED","typed":{"metric":"tympanograms","side":"%s","valueKey":"%s"}}`, side, valueKey)
}

// rawPresetMapping D-03 透传映射(未配路径不回填,Q-06 确认后升级强类型)。
const rawPresetMapping = `{"nsPrefix":"dpgram200","source":"RAW"}`

// buildTstPresetItemSpecs 组装全部预置条目单侧模板(展开后 58 条,PRD §5.7 明细)。
func buildTstPresetItemSpecs() []tstPresetItemSpec {
	specs := []tstPresetItemSpec{
		// 耳科检查(附录 5.3,纯人工)
		{typeCode: "EAR_EXAM", codeBase: "TM_INTACT", nameBase: "鼓膜完整性", dataType: hearingtestV1.DataType_ENUM, entryMode: hearingtestV1.EntryMode_MANUAL,
			options: []*hearingtestV1.TestItemOption{popt("完整", "intact"), popt("穿孔", "perforated")}},
		{typeCode: "EAR_EXAM", codeBase: "CERUMEN", nameBase: "耵聍栓塞", dataType: hearingtestV1.DataType_ENUM, entryMode: hearingtestV1.EntryMode_MANUAL,
			options: []*hearingtestV1.TestItemOption{popt("无", "none"), popt("有", "present")}},
		{typeCode: "EAR_EXAM", codeBase: "CANAL_FB", nameBase: "外耳道异物", dataType: hearingtestV1.DataType_ENUM, entryMode: hearingtestV1.EntryMode_MANUAL,
			options: []*hearingtestV1.TestItemOption{popt("无", "none"), popt("有", "present")}},
		{typeCode: "EAR_EXAM", codeBase: "EAR_EXAM_NOTE", nameBase: "耳科检查备注", dataType: hearingtestV1.DataType_TEXT, entryMode: hearingtestV1.EntryMode_MANUAL, textMaxLen: 200},
	}
	// 纯音测听五频点(设备回填,dB HL,-10~120)
	for _, freq := range []int{500, 1000, 2000, 4000, 8000} {
		specs = append(specs, tstPresetItemSpec{
			typeCode: "PURE_TONE", codeBase: fmt.Sprintf("PT_%d", freq), nameBase: fmt.Sprintf("%dHz阈值", freq),
			dataType: hearingtestV1.DataType_NUMBER, entryMode: hearingtestV1.EntryMode_DEVICE,
			unit: "dB HL", valueMin: f(-10), valueMax: f(120), decimals: 0,
			mappingFmt: fmt.Sprintf(`tone:%d`, freq), // 占位标记,展开时替换为 tonePresetMapping
		})
	}
	specs = append(specs,
		// PTA 系统计算(四频均值,不取设备值不许人工覆盖,总 PRD §6.2)
		tstPresetItemSpec{typeCode: "PURE_TONE", codeBase: "PT_PTA", nameBase: "PTA均值", dataType: hearingtestV1.DataType_NUMBER,
			entryMode: hearingtestV1.EntryMode_COMPUTED, unit: "dB HL", valueMin: f(-10), valueMax: f(120), decimals: 1},
		tstPresetItemSpec{typeCode: "PURE_TONE", codeBase: "PT_NOTE", nameBase: "纯音测听备注", dataType: hearingtestV1.DataType_TEXT,
			entryMode: hearingtestV1.EntryMode_MANUAL, textMaxLen: 200},
		// 言语 SRS(映射空置,Q-05/CT-07 确认后配 TYPED)
		tstPresetItemSpec{typeCode: "SPEECH", codeBase: "SRS", nameBase: "言语识别率", dataType: hearingtestV1.DataType_NUMBER,
			entryMode: hearingtestV1.EntryMode_DEVICE, unit: "%", valueMin: f(0), valueMax: f(100), decimals: 0},
	)
	// OAE+阻抗:鼓室图强类型键(附录 5.6;Start/Stop/Speed 依赖 CT-03 引擎扩展)
	impSpecs := []struct {
		codeBase, nameBase, unit, valueKey string
		min, max                           float64
		decimals                           uint32
	}{
		{"IMP_PROBE_HZ", "探测音频率", "Hz", "probeToneFrequencyHz", 226, 1000, 0},
		{"IMP_START", "起始压力", "daPa", "startDaPa", -600, 400, 0},
		{"IMP_STOP", "终止压力", "daPa", "stopDaPa", -600, 400, 0},
		{"IMP_SPEED", "压力变化速率", "daPa/s", "sweepSpeed", 0, 600, 0},
		{"IMP_ECV", "耳道容积", "ml", "ecvMl", 0, 5, 1},
		{"IMP_PEAK", "峰值声导纳", "mmho", "staticAdmittanceMmho", 0, 10, 2},
		{"IMP_TPP", "峰值压力", "daPa", "tppDaPa", -600, 400, 0},
		{"IMP_TW", "鼓室图宽度", "daPa", "twDaPa", 0, 600, 0},
	}
	for _, is := range impSpecs {
		specs = append(specs, tstPresetItemSpec{
			typeCode: "OAE_IMPEDANCE", codeBase: is.codeBase, nameBase: is.nameBase,
			dataType: hearingtestV1.DataType_NUMBER, entryMode: hearingtestV1.EntryMode_DEVICE,
			unit: is.unit, valueMin: f(is.min), valueMax: f(is.max), decimals: is.decimals,
			mappingFmt: "imp:" + is.valueKey, // 占位标记
		})
	}
	// 鼓室图分型(ENUM,SM-03 判定输入)
	specs = append(specs, tstPresetItemSpec{
		typeCode: "OAE_IMPEDANCE", codeBase: "IMP_TYMP_TYPE", nameBase: "鼓室图类型",
		dataType: hearingtestV1.DataType_ENUM, entryMode: hearingtestV1.EntryMode_DEVICE,
		options:    []*hearingtestV1.TestItemOption{popt("A型", "A"), popt("As型", "As"), popt("Ad型", "Ad"), popt("B型", "B"), popt("C型", "C")},
		mappingFmt: "imp:tympType",
	})
	// D-03 透传字段(TEXT+RAW,Q-06 确认前不回填)
	for i := 0; i < 4; i++ {
		specs = append(specs, tstPresetItemSpec{
			typeCode: "OAE_IMPEDANCE", codeBase: fmt.Sprintf("OAE_FREQ2_%02d", i), nameBase: fmt.Sprintf("Frequency 2 [%02d]", i),
			dataType: hearingtestV1.DataType_TEXT, entryMode: hearingtestV1.EntryMode_DEVICE, textMaxLen: 200, mappingFmt: "raw"})
	}
	for i := 0; i < 4; i++ {
		specs = append(specs, tstPresetItemSpec{
			typeCode: "OAE_IMPEDANCE", codeBase: fmt.Sprintf("OAE_RESULT_%02d", i), nameBase: fmt.Sprintf("Single Result [%02d]", i),
			dataType: hearingtestV1.DataType_TEXT, entryMode: hearingtestV1.EntryMode_DEVICE, textMaxLen: 200, mappingFmt: "raw"})
	}
	return specs
}

// resolvePresetMapping 展开映射占位标记为最终 JSON(tone:{freq} / imp:{valueKey} / raw)。
func resolvePresetMapping(marker, sideKey string) string {
	switch {
	case marker == "":
		return ""
	case marker == "raw":
		return rawPresetMapping
	case len(marker) > 5 && marker[:5] == "tone:":
		var freq int
		fmt.Sscanf(marker[5:], "%d", &freq)
		return tonePresetMapping(sideKey, freq)
	case len(marker) > 4 && marker[:4] == "imp:":
		return impPresetMapping(sideKey, marker[4:])
	default:
		return ""
	}
}

// seedTstPresets 预置数据种子(PRD §5.7):4 类型 + 58 条目 + 标准听筛组合模板。
// 幂等 only-insert:按 code/名称判存,不覆盖运营校准;SystemViewer 上下文写入(当前部署形态
// 业务数据位于租户 0/平台上下文,与 QUE/STO/DEV 交付形态一致;多租户扩展时随租户创建钩子演进)。
// 失败仅告警不阻断启动(下次重启重试,缺失由 AC-16 验收暴露)。
func seedTstPresets(ctx context.Context, log logHelper, typeRepo *data.TstTestTypeRepo, itemRepo *data.TstTestItemRepo, comboRepo *data.TstTestComboRepo, comboItemRepo *data.TstTestComboItemRepo) {
	seedCtx := appViewer.NewSystemViewerContext(ctx)
	// 1) 类型:判存缺失补插,并取 code→id 映射
	typeIDs, err := seedPresetTypes(seedCtx, typeRepo)
	if err != nil {
		log.Errorf("TST 预置类型种子失败: %s", err.Error())
		return
	}
	// 2) 条目:批量判存缺失补插(映射经严格校验器把关),并取 code→id 映射
	itemIDs, orderedCodes, err := seedPresetItems(seedCtx, itemRepo, typeIDs)
	if err != nil {
		log.Errorf("TST 预置条目种子失败: %s", err.Error())
		return
	}
	// 3) 标准听筛组合模板:判存缺失创建并挂载全部条目
	if err := seedPresetCombo(seedCtx, comboRepo, comboItemRepo, itemIDs, orderedCodes); err != nil {
		log.Errorf("TST 预置组合模板种子失败: %s", err.Error())
		return
	}
	log.Infof("TST 预置数据种子完成(types=%d items=%d)", len(typeIDs), len(itemIDs))
}

// logHelper 种子日志最小接口(避免直接耦合 log.Helper 具体类型)。
type logHelper interface {
	Infof(format string, a ...interface{})
	Errorf(format string, a ...interface{})
	Warnf(format string, a ...interface{})
}

// seedPresetTypes 预置类型 only-insert,返回 code→id。
func seedPresetTypes(ctx context.Context, typeRepo *data.TstTestTypeRepo) (map[string]uint32, error) {
	codes := make([]string, 0, len(tstPresetTypes))
	for _, t := range tstPresetTypes {
		codes = append(codes, t.code)
	}
	existing, err := typeRepo.GetByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]uint32, len(codes))
	for _, e := range existing {
		ids[e.Code] = e.ID
	}
	// 缺失补插
	for _, t := range tstPresetTypes {
		if _, ok := ids[t.code]; ok {
			continue
		}
		req := &hearingtestV1.CreateTestTypeRequest{Data: &hearingtestV1.TestType{
			Name: trans.Ptr(t.name), Code: trans.Ptr(t.code),
			IsPreset: trans.Ptr(true), SortOrder: trans.Ptr(t.sortOrder), IsEnabled: trans.Ptr(true),
		}}
		if err := typeRepo.Create(ctx, req); err != nil {
			return nil, err
		}
	}
	// 重查取全量 id
	all, err := typeRepo.GetByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	for _, e := range all {
		ids[e.Code] = e.ID
	}
	return ids, nil
}

// seedPresetItems 预置条目 only-insert(单次批量判存),返回 code→id 与挂载顺序 code 序列。
func seedPresetItems(ctx context.Context, itemRepo *data.TstTestItemRepo, typeIDs map[string]uint32) (map[string]uint32, []string, error) {
	specs := buildTstPresetItemSpecs()
	// 逐侧展开(右耳先于左耳)并保持挂载顺序
	type expanded struct {
		spec tstPresetItemSpec
		code string
		name string
		side hearingtestV1.Side
		key  string
	}
	var items []expanded
	for _, spec := range specs {
		for _, sd := range tstPresetSides {
			items = append(items, expanded{
				spec: spec,
				code: spec.codeBase + "_" + sd.suffix,
				name: sd.label + spec.nameBase,
				side: sd.side,
				key:  sd.mapKey,
			})
		}
	}
	// 单次批量判存(禁循环逐条查库)
	codes := make([]string, 0, len(items))
	for _, it := range items {
		codes = append(codes, it.code)
	}
	existing, err := itemRepo.GetByCodes(ctx, codes)
	if err != nil {
		return nil, nil, err
	}
	ids := make(map[string]uint32, len(codes))
	for _, e := range existing {
		ids[e.Code] = e.ID
	}
	// 缺失补插(映射经严格校验器把关,保证种子与校验规则不漂移)
	for i, it := range items {
		if _, ok := ids[it.code]; ok {
			continue
		}
		if err := createPresetItem(ctx, itemRepo, it.spec, it.code, it.name, it.side, it.key, typeIDs, uint32((i+1)*10)); err != nil {
			return nil, nil, err
		}
	}
	// 重查取全量 id
	all, err := itemRepo.GetByCodes(ctx, codes)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range all {
		ids[e.Code] = e.ID
	}
	return ids, codes, nil
}

// createPresetItem 单条预置条目落库(映射先经 0008 严格校验器)。
func createPresetItem(ctx context.Context, itemRepo *data.TstTestItemRepo, spec tstPresetItemSpec, code, name string, side hearingtestV1.Side, sideKey string, typeIDs map[string]uint32, sortOrder uint32) error {
	mapping := resolvePresetMapping(spec.mappingFmt, sideKey)
	// 种子映射自校验(与运行期校验规则同源)
	if mapping != "" {
		if _, err := validateMappingStrict(mapping, spec.dataType, side); err != nil {
			return fmt.Errorf("预置条目 %s 映射非法: %w", code, err)
		}
	}
	d := &hearingtestV1.TestItem{
		TestTypeId: trans.Ptr(typeIDs[spec.typeCode]),
		Name:       trans.Ptr(name),
		Code:       trans.Ptr(code),
		DataType:   trans.Ptr(spec.dataType),
		Side:       trans.Ptr(side),
		EntryMode:  trans.Ptr(spec.entryMode),
		IsPreset:   trans.Ptr(true),
		SortOrder:  trans.Ptr(sortOrder),
		IsEnabled:  trans.Ptr(true),
	}
	// 分支字段(仅对应类型携带)
	if spec.unit != "" {
		d.Unit = trans.Ptr(spec.unit)
	}
	d.ValueMin = spec.valueMin
	d.ValueMax = spec.valueMax
	if spec.decimals > 0 {
		d.Decimals = trans.Ptr(spec.decimals)
	}
	if spec.textMaxLen > 0 {
		d.TextMaxLen = trans.Ptr(spec.textMaxLen)
	}
	if len(spec.options) > 0 {
		d.EnumOptions = spec.options
	}
	if mapping != "" {
		d.XmlMapping = trans.Ptr(mapping)
	}
	return itemRepo.Create(ctx, &hearingtestV1.CreateTestItemRequest{Data: d})
}

// seedPresetCombo 预置"标准听筛组合"模板 only-insert(创建+全量挂载单事务)。
func seedPresetCombo(ctx context.Context, comboRepo *data.TstTestComboRepo, comboItemRepo *data.TstTestComboItemRepo, itemIDs map[string]uint32, orderedCodes []string) error {
	exist, err := comboRepo.IsNameExist(ctx, tstPresetComboName, true, 0)
	if err != nil {
		return err
	}
	if exist {
		return nil
	}
	// 挂载输入按 §5.7 顺序(展开序=类型序×侧别序)
	inputs := make([]*hearingtestV1.ReplaceComboItemInput, 0, len(orderedCodes))
	for i, code := range orderedCodes {
		id, ok := itemIDs[code]
		if !ok {
			return fmt.Errorf("预置条目缺失: %s", code)
		}
		inputs = append(inputs, &hearingtestV1.ReplaceComboItemInput{TestItemId: id, SortOrder: uint32((i + 1) * 10)})
	}
	return data.WithTx(ctx, comboRepo.Client(), func(tx *ent.Tx) error {
		created, err := comboRepo.CreateWithTx(ctx, tx, &hearingtestV1.TestCombo{
			Name:          trans.Ptr(tstPresetComboName),
			Description:   trans.Ptr("预置标准听筛组合(耳科检查→纯音测听→言语→OAE+阻抗)"),
			IsTemplate:    trans.Ptr(true),
			IsPreset:      trans.Ptr(true),
			Status:        trans.Ptr(hearingtestV1.TestComboStatus_DRAFT),
			StructVersion: trans.Ptr(uint32(1)),
			SourceType:    trans.Ptr(hearingtestV1.ComboSourceType_NEW),
			IsEnabled:     trans.Ptr(true),
		})
		if err != nil {
			return err
		}
		return comboItemRepo.ReplaceByComboIDInTx(ctx, tx, created.ID, inputs, 0)
	})
}
