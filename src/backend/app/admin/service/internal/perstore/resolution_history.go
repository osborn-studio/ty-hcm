// 身份更正历史只核验已加载实体，不修改输入或访问外部服务。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// resolutionTarget 以对象类别和稳定键定位一张清单中的更正项。
type resolutionTarget struct {
	targetType string // 更正对象类别
	targetKey  string // 更正对象稳定键
}

// CheckResolutionHistory 核验单张身份更正清单及拆分所需的原合并清单。
func CheckResolutionHistory(rows, prior []*ent.HcmPerResolution) error {
	// 所有类型先满足同一清单结构、对象、引用和人员键约束。
	if err := checkResolutionRows(rows); err != nil {
		return err
	}
	// 拆分须逐项接续另一张原合并修订，其余类型不得携带原清单。
	if rows[0].Kind == "SPLIT" {
		return checkResolutionSplit(rows, prior)
	}
	if len(prior) != 0 {
		return roles.ErrConflict
	}
	return nil
}

// checkResolutionRows 校验非空清单的统一表头、连续项号和对象唯一性。
func checkResolutionRows(rows []*ent.HcmPerResolution) error {
	if len(rows) == 0 {
		return roles.ErrConflict
	}
	seen := make(map[resolutionTarget]bool, len(rows))
	// 每行先校验自身，再与首行核对统一表头和同一对人员。
	for i, row := range rows {
		if !validResolutionRow(row) || !sameResolutionHeader(row, rows[0]) {
			return roles.ErrConflict
		}
		key := resolutionTarget{targetType: row.TargetType, targetKey: row.TargetKey}
		if row.Ordinal != int32(i+1) || !validResolutionKind(row) || seen[key] {
			return roles.ErrConflict
		}
		seen[key] = true
	}
	return nil
}

// validResolutionRow 校验正数标识、非空人员键、对象键及三项依据引用。
func validResolutionRow(row *ent.HcmPerResolution) bool {
	if row == nil || row.TenantID <= 0 || row.BookID <= 0 || row.RevisionID <= 0 {
		return false
	}
	if row.OldPersonID == nil || *row.OldPersonID <= 0 || row.NewPersonID == nil || *row.NewPersonID <= 0 {
		return false
	}
	if row.TargetKey == "" || row.BeforeRef == "" || row.AfterRef == "" || row.BeforeRef == row.AfterRef || row.ProofRef == "" {
		return false
	}
	return validResolutionTarget(row.TargetType)
}

// validResolutionTarget 判断更正对象是否属于受控类别。
func validResolutionTarget(targetType string) bool {
	switch targetType {
	case "IDENTIFIER", "BINDING", "EMPLOYMENT", "SEGMENT", "HANDOFF":
		return true
	default:
		return false
	}
}

// sameResolutionHeader 判断两行是否属于同一修订并采用同一对人员。
func sameResolutionHeader(row, first *ent.HcmPerResolution) bool {
	return row.TenantID == first.TenantID && row.BookID == first.BookID &&
		row.RevisionID == first.RevisionID && row.Kind == first.Kind &&
		*row.OldPersonID == *first.OldPersonID && *row.NewPersonID == *first.NewPersonID
}

// validResolutionKind 校验更正类型对应的对象范围和人员变化方向。
func validResolutionKind(row *ent.HcmPerResolution) bool {
	switch row.Kind {
	case "MERGE", "SPLIT":
		return *row.OldPersonID != *row.NewPersonID
	case "NUMBER":
		return row.TargetType == "IDENTIFIER" && *row.OldPersonID == *row.NewPersonID
	default:
		return false
	}
}

// CheckSplitImpact 在尚无修订号的申请阶段只检查归属，不为草稿推算编号。
func CheckSplitImpact(rows, prior []*ent.HcmPerResolution) error {
	if len(rows) == 0 || len(rows) != len(prior) || checkResolutionRows(prior) != nil || prior[0].Kind != "MERGE" {
		return roles.ErrConflict
	}
	original := indexResolutionRows(prior)
	for _, row := range rows {
		if row == nil || row.Kind != "SPLIT" || row.OldPersonID == nil || row.NewPersonID == nil || row.TenantID != prior[0].TenantID || row.BookID != prior[0].BookID {
			return roles.ErrConflict
		}
		// 原始引用不能在拆分时被重复认领。
		key := resolutionTarget{row.TargetType, row.TargetKey}
		before := original[key]
		if before == nil || !reversedResolution(row, before) || row.AfterRef == "" || row.AfterRef == row.BeforeRef {
			return roles.ErrConflict
		}
		delete(original, key)
	}
	return nil
}

// checkResolutionSplit 核验完整的另一张原合并修订及逐项反向归属。
func checkResolutionSplit(rows, prior []*ent.HcmPerResolution) error {
	if len(prior) == 0 || len(prior) != len(rows) || prior[0] == nil || !validResolutionPrior(rows[0], prior[0]) {
		return roles.ErrConflict
	}
	return CheckSplitImpact(rows, prior)
}

// validResolutionPrior 判断原修订是否属于同企业同账套的另一张修订。
func validResolutionPrior(row, prior *ent.HcmPerResolution) bool {
	return row.TenantID == prior.TenantID && row.BookID == prior.BookID && row.RevisionID != prior.RevisionID
}

// indexResolutionRows 建立只读对象索引，不调整输入切片顺序。
func indexResolutionRows(rows []*ent.HcmPerResolution) map[resolutionTarget]*ent.HcmPerResolution {
	indexed := make(map[resolutionTarget]*ent.HcmPerResolution, len(rows))
	// 基础校验已保证对象键唯一。
	for _, row := range rows {
		indexed[resolutionTarget{targetType: row.TargetType, targetKey: row.TargetKey}] = row
	}
	return indexed
}

// reversedResolution 核验拆分人员反向归属及原依据接续，新依据独立留存。
func reversedResolution(row, prior *ent.HcmPerResolution) bool {
	return *row.OldPersonID == *prior.NewPersonID && *row.NewPersonID == *prior.OldPersonID &&
		row.BeforeRef == prior.AfterRef
}
