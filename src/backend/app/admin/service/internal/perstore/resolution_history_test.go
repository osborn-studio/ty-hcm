// 身份合并、拆分与工号更正历史仅使用合成实体，验证纯函数规则及输入不变性。
package perstore

import (
	"errors"
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// perResolutionCase 描述对合法合并清单的一项冲突改动。
type perResolutionCase struct {
	name   string                        // 场景名称
	change func([]*ent.HcmPerResolution) // 冲突改动
}

// perResolutionSplitCase 描述对合法拆分及其原合并清单的一项冲突改动。
type perResolutionSplitCase struct {
	name   string                                                 // 场景名称
	change func([]*ent.HcmPerResolution, []*ent.HcmPerResolution) // 冲突改动
}

// perResolutionID 返回独立的合成人员标识指针。
func perResolutionID(value int64) *int64 {
	return &value
}

// perResolutionRow 返回同一企业、账套和修订中的一条合成更正中项。
func perResolutionRow(ordinal int32, kind, targetType, targetKey string) *ent.HcmPerResolution {
	return &ent.HcmPerResolution{
		TenantID: 1, BookID: 2, RevisionID: 3, Ordinal: ordinal, Kind: kind,
		TargetType: targetType, TargetKey: targetKey,
		OldPersonID: perResolutionID(10), NewPersonID: perResolutionID(20),
		BeforeRef: "before-" + targetKey, AfterRef: "after-" + targetKey, ProofRef: "proof-" + targetKey,
	}
}

// perResolutionMerge 返回覆盖全部对象类别的合法合并清单。
func perResolutionMerge() []*ent.HcmPerResolution {
	targets := []string{"IDENTIFIER", "BINDING", "EMPLOYMENT", "SEGMENT", "HANDOFF"}
	rows := make([]*ent.HcmPerResolution, 0, len(targets))
	// 每个对象使用不同的稳定键和连续项号。
	for i, target := range targets {
		rows = append(rows, perResolutionRow(int32(i+1), "MERGE", target, target))
	}
	return rows
}

// perResolutionNumber 返回保留同一人员且只改标识的合法工号更正。
func perResolutionNumber() []*ent.HcmPerResolution {
	row := perResolutionRow(1, "NUMBER", "IDENTIFIER", "number")
	row.NewPersonID = perResolutionID(10)
	return []*ent.HcmPerResolution{row}
}

// perResolutionSplit 返回对象顺序相反且逐项反向归属的合法拆分及原合并清单。
func perResolutionSplit() ([]*ent.HcmPerResolution, []*ent.HcmPerResolution) {
	prior := perResolutionMerge()
	// 原合并使用另一修订，并保留每项原始前后依据。
	for _, row := range prior {
		row.RevisionID = 2
		row.BeforeRef, row.AfterRef = "origin-before-"+row.TargetKey, "origin-after-"+row.TargetKey
	}
	rows := make([]*ent.HcmPerResolution, 0, len(prior))
	// 新清单反向排列，但项号仍从一起连续，拆分后依据独立留存。
	for i := range prior {
		original := prior[len(prior)-1-i]
		row := perResolutionRow(int32(i+1), "SPLIT", original.TargetType, original.TargetKey)
		row.OldPersonID, row.NewPersonID = perResolutionID(20), perResolutionID(10)
		row.BeforeRef, row.AfterRef = original.AfterRef, "split-after-"+original.TargetKey
		rows = append(rows, row)
	}
	return rows, prior
}

// perResolutionExpectConflict 核对业务冲突统一使用角色域冲突哨兵。
func perResolutionExpectConflict(t *testing.T, rows, prior []*ent.HcmPerResolution) {
	t.Helper()
	if err := CheckResolutionHistory(rows, prior); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("期望 %v，实际 %v", roles.ErrConflict, err)
	}
}

// TestPERResolutionAcceptsMergeAndNumber 验证合法合并及同人异号更正均可通过。
func TestPERResolutionAcceptsMergeAndNumber(t *testing.T) {
	if err := CheckResolutionHistory(perResolutionMerge(), nil); err != nil {
		t.Fatalf("合法合并被拒绝：%v", err)
	}
	// 工号更正只允许标识对象且前后同人。
	if err := CheckResolutionHistory(perResolutionNumber(), nil); err != nil {
		t.Fatalf("合法工号更正被拒绝：%v", err)
	}
}

// TestPERResolutionAcceptsReorderedSplit 验证拆分可重排对象并采用独立的新依据。
func TestPERResolutionAcceptsReorderedSplit(t *testing.T) {
	rows, prior := perResolutionSplit()
	if err := CheckResolutionHistory(rows, prior); err != nil {
		t.Fatalf("合法重排序拆分被拒绝：%v", err)
	}
	// 新依据也可以恢复原依据，但不能据此省略独立核验引用。
	for i, row := range rows {
		row.AfterRef = prior[len(prior)-1-i].BeforeRef
	}
	if err := CheckResolutionHistory(rows, prior); err != nil {
		t.Fatalf("恢复原依据的合法拆分被拒绝：%v", err)
	}
}

// perResolutionStructureCases 提供清单表头、项号、类型和对象结构反例。
func perResolutionStructureCases() []perResolutionCase {
	return []perResolutionCase{
		{"空行", func(v []*ent.HcmPerResolution) { v[0] = nil }},
		{"首项不是一", func(v []*ent.HcmPerResolution) { v[0].Ordinal = 0 }},
		{"项号断档", func(v []*ent.HcmPerResolution) { v[1].Ordinal = 3 }},
		{"企业非正", func(v []*ent.HcmPerResolution) { v[0].TenantID = 0 }},
		{"企业混用", func(v []*ent.HcmPerResolution) { v[1].TenantID = 9 }},
		// 账套和修订不能跨单混用。
		{"账套非正", func(v []*ent.HcmPerResolution) { v[0].BookID = 0 }},
		{"账套混用", func(v []*ent.HcmPerResolution) { v[1].BookID = 9 }},
		{"修订非正", func(v []*ent.HcmPerResolution) { v[0].RevisionID = 0 }},
		{"修订混用", func(v []*ent.HcmPerResolution) { v[1].RevisionID = 9 }},
		{"更正类型非法", func(v []*ent.HcmPerResolution) { v[0].Kind = "OTHER" }},
		{"更正类型混用", func(v []*ent.HcmPerResolution) { v[1].Kind = "SPLIT" }},
		{"对象类型非法", func(v []*ent.HcmPerResolution) { v[0].TargetType = "OTHER" }},
	}
}

// perResolutionReferenceCases 提供对象唯一性、依据引用和人员键反例。
func perResolutionReferenceCases() []perResolutionCase {
	return []perResolutionCase{
		{"对象键为空", func(v []*ent.HcmPerResolution) { v[0].TargetKey = "" }},
		{"对象重复", func(v []*ent.HcmPerResolution) { v[1].TargetType, v[1].TargetKey = v[0].TargetType, v[0].TargetKey }},
		{"原依据为空", func(v []*ent.HcmPerResolution) { v[0].BeforeRef = "" }},
		{"新依据为空", func(v []*ent.HcmPerResolution) { v[0].AfterRef = "" }},
		{"核验引用为空", func(v []*ent.HcmPerResolution) { v[0].ProofRef = "" }},
		{"前后依据相同", func(v []*ent.HcmPerResolution) { v[0].AfterRef = v[0].BeforeRef }},
		// 合拆双方都必须是可回读的真实人员。
		{"原人员为空", func(v []*ent.HcmPerResolution) { v[0].OldPersonID = nil }},
		{"原人员非正", func(v []*ent.HcmPerResolution) { v[0].OldPersonID = perResolutionID(-1) }},
		{"新人员为空", func(v []*ent.HcmPerResolution) { v[0].NewPersonID = nil }},
		{"新人员非正", func(v []*ent.HcmPerResolution) { v[0].NewPersonID = perResolutionID(0) }},
		{"原人员混用", func(v []*ent.HcmPerResolution) { v[1].OldPersonID = perResolutionID(11) }},
		{"新人员混用", func(v []*ent.HcmPerResolution) { v[1].NewPersonID = perResolutionID(21) }},
	}
}

// perResolutionInvalidRowCases 汇总全部单行及跨行冲突场景。
func perResolutionInvalidRowCases() []perResolutionCase {
	cases := perResolutionStructureCases()
	return append(cases, perResolutionReferenceCases()...)
}

// TestPERResolutionRejectsInvalidRows 验证清单结构、对象、引用及人员键的非法输入。
func TestPERResolutionRejectsInvalidRows(t *testing.T) {
	perResolutionExpectConflict(t, nil, nil)
	// 每项非法改动均独立执行。
	for _, tc := range perResolutionInvalidRowCases() {
		t.Run(tc.name, func(t *testing.T) {
			rows := perResolutionMerge()
			tc.change(rows)
			perResolutionExpectConflict(t, rows, nil)
		})
	}
}

// TestPERResolutionRejectsInvalidKindRules 验证各类更正的人员关系、对象及原清单边界。
func TestPERResolutionRejectsInvalidKindRules(t *testing.T) {
	merge := perResolutionRow(1, "MERGE", "IDENTIFIER", "id")
	merge.NewPersonID = perResolutionID(10)
	perResolutionExpectConflict(t, []*ent.HcmPerResolution{merge}, nil)
	// 工号更正不得换人，也不得更正标识以外的对象。
	number := perResolutionNumber()
	number[0].NewPersonID = perResolutionID(20)
	perResolutionExpectConflict(t, number, nil)
	number = perResolutionNumber()
	number[0].TargetType = "BINDING"
	perResolutionExpectConflict(t, number, nil)
	// 合并和工号更正均不得携带拆分原清单。
	perResolutionExpectConflict(t, perResolutionMerge(), perResolutionMerge())
	perResolutionExpectConflict(t, perResolutionNumber(), perResolutionMerge())
}

// perResolutionPriorRowCases 提供原合并清单自身的结构和引用反例。
func perResolutionPriorRowCases() []perResolutionSplitCase {
	return []perResolutionSplitCase{
		{"原清单空行", func(_, p []*ent.HcmPerResolution) { p[0] = nil }},
		{"原清单项号断档", func(_, p []*ent.HcmPerResolution) { p[1].Ordinal = 3 }},
		{"原清单对象重复", func(_, p []*ent.HcmPerResolution) { p[1].TargetType, p[1].TargetKey = p[0].TargetType, p[0].TargetKey }},
		{"原清单核验为空", func(_, p []*ent.HcmPerResolution) { p[0].ProofRef = "" }},
		{"原清单类型不是合并", func(_, p []*ent.HcmPerResolution) { p[0].Kind = "NUMBER" }},
	}
}

// perResolutionPriorScopeCases 提供原合并修订及企业账套范围反例。
func perResolutionPriorScopeCases() []perResolutionSplitCase {
	return []perResolutionSplitCase{
		{"原清单修订相同", func(_, p []*ent.HcmPerResolution) {
			for _, row := range p {
				row.RevisionID = 3
			}
		}},
		// 引用的原件也必须在本企业本账套。
		{"原清单企业不同", func(_, p []*ent.HcmPerResolution) {
			for _, row := range p {
				row.TenantID = 9
			}
		}},
		{"原清单账套不同", func(_, p []*ent.HcmPerResolution) {
			for _, row := range p {
				row.BookID = 9
			}
		}},
	}
}

// perResolutionSplitOwnershipCases 提供对象匹配、反向归属和依据接续反例。
func perResolutionSplitOwnershipCases() []perResolutionSplitCase {
	return []perResolutionSplitCase{
		{"拆分对象不存在", func(v, _ []*ent.HcmPerResolution) { v[0].TargetKey = "unknown" }},
		{"拆分前后人员未反向", func(v, _ []*ent.HcmPerResolution) {
			for _, row := range v {
				row.OldPersonID, row.NewPersonID = perResolutionID(10), perResolutionID(20)
			}
		}},
		{"拆分原依据不接续", func(v, _ []*ent.HcmPerResolution) { v[0].BeforeRef = "unrelated" }},
	}
}

// perResolutionInvalidSplitCases 汇总原清单和拆分映射冲突场景。
func perResolutionInvalidSplitCases() []perResolutionSplitCase {
	cases := perResolutionPriorRowCases()
	cases = append(cases, perResolutionPriorScopeCases()...)
	return append(cases, perResolutionSplitOwnershipCases()...)
}

// TestPERResolutionRejectsInvalidSplit 验证原合并完整性、另一修订及逐项反向归属。
func TestPERResolutionRejectsInvalidSplit(t *testing.T) {
	rows, _ := perResolutionSplit()
	perResolutionExpectConflict(t, rows, nil)
	perResolutionExpectConflict(t, rows[:len(rows)-1], perResolutionMerge())
	// 每项拆分冲突均独立执行。
	for _, tc := range perResolutionInvalidSplitCases() {
		t.Run(tc.name, func(t *testing.T) {
			rows, prior := perResolutionSplit()
			tc.change(rows, prior)
			perResolutionExpectConflict(t, rows, prior)
		})
	}
}

// perResolutionCloneRows 深复制清单及人员指针，用于检测输入是否被修改。
func perResolutionCloneRows(rows []*ent.HcmPerResolution) []*ent.HcmPerResolution {
	clones := make([]*ent.HcmPerResolution, len(rows))
	// 逐行复制实体和两个可选人员键。
	for i, row := range rows {
		clone := *row
		clone.OldPersonID, clone.NewPersonID = perResolutionID(*row.OldPersonID), perResolutionID(*row.NewPersonID)
		clones[i] = &clone
	}
	return clones
}

// TestPERResolutionDoesNotChangeInputs 验证成功核验不改清单顺序、实体或人员指针值。
func TestPERResolutionDoesNotChangeInputs(t *testing.T) {
	rows, prior := perResolutionSplit()
	rowsBefore, priorBefore := perResolutionCloneRows(rows), perResolutionCloneRows(prior)
	if err := CheckResolutionHistory(rows, prior); err != nil {
		t.Fatalf("合法拆分被拒绝：%v", err)
	}
	// 原始切片与深复制快照必须保持完全一致。
	if !reflect.DeepEqual(rows, rowsBefore) || !reflect.DeepEqual(prior, priorBefore) {
		t.Fatal("历史核验修改了输入清单或实体")
	}
}
