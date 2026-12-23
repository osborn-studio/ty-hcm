// 候选核对只做批量读取：批次、底座文件和其他引用各读取一次，不逐条查库。
package perstore

import (
	"context"
	"math"
	"slices"

	// 底座文件沿用调用方视图读取，归属在核对阶段逐项确认。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
)

// exportCleanupObject 通过全部核对的临时文件记录及其受控物理对象。
type exportCleanupObject struct {
	id  int64          // 名册文件记录标识
	obj MaterialObject // 受控物理对象
}

// exportCleanupRefs 一页候选涉及的原受理批次、底座文件和其他引用。
type exportCleanupRefs struct {
	batches map[int64]*ent.HcmPerBatch // 原受理批次
	files   map[uint32]*ent.File       // 底座文件记录
	shares  map[int64]int              // 每个底座文件被名册文件记录引用的次数
	flows   map[int64]bool             // 被审批流程文件关联占用的底座文件
}

// exportFileUse 一条引用候选底座文件的名册文件记录。
type exportFileUse struct {
	ID     int64 `json:"id"`      // 引用方名册文件记录标识
	FileID int64 `json:"file_id"` // 被引用的底座文件标识
}

// exportFlowUse 一条占用候选底座文件的审批流程文件关联。
type exportFlowUse struct {
	FileID int64 `json:"file_id"` // 被占用的底座文件标识
}

// loadExportRefs 先读取批次与底座文件，再读取其他引用，均按标识一次性批量读取。
func loadExportRefs(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerArtifact) (*exportCleanupRefs, error) {
	batchIDs, fileIDs := exportRefIDs(rows)
	refs, err := exportCleanupOwners(ctx, tx, batchIDs, fileIDs)
	if err != nil {
		return nil, err
	}
	// 其他名册文件记录和审批流程对同一文件的引用一并批量读取。
	if err = exportCleanupUses(ctx, tx, refs, fileIDs); err != nil {
		return nil, err
	}
	return refs, nil
}

// exportRefIDs 汇总一页候选涉及的批次标识和底座文件标识。
func exportRefIDs(rows []*ent.HcmPerArtifact) ([]int64, []int64) {
	batchIDs, fileIDs := make([]int64, 0, len(rows)), make([]int64, 0, len(rows))
	// 每条候选恰好对应一个批次和一个底座文件。
	for _, row := range rows {
		batchIDs, fileIDs = append(batchIDs, row.BatchID), append(fileIDs, row.FileID)
	}
	return batchIDs, fileIDs
}

// exportCleanupOwners 一次读取本页涉及的原受理批次和底座文件记录。
func exportCleanupOwners(ctx context.Context, tx *ent.Tx, batchIDs, fileIDs []int64) (*exportCleanupRefs, error) {
	batches, err := tx.HcmPerBatch.Query().Where(hcmperbatch.IDIn(batchIDs...)).All(ctx)
	if err != nil {
		return nil, exportCleanupFailure("读取批次", err)
	}
	// 文件标识越界的记录不参与读取，缺失的文件在核对阶段按保留处理。
	files, err := tx.File.Query().Where(file.IDIn(exportFileKeys(fileIDs)...)).All(ctx)
	if err != nil {
		return nil, exportCleanupFailure("读取文件", err)
	}
	return &exportCleanupRefs{
		batches: exportIndex(batches, func(row *ent.HcmPerBatch) int64 { return row.ID }),
		files:   exportIndex(files, func(row *ent.File) uint32 { return row.ID }),
	}, nil
}

// exportCleanupUses 一次读取其他名册文件记录和审批流程对候选文件的引用。
func exportCleanupUses(ctx context.Context, tx *ent.Tx, refs *exportCleanupRefs, fileIDs []int64) error {
	var uses []exportFileUse
	err := tx.HcmPerArtifact.Query().Where(hcmperartifact.FileIDIn(fileIDs...)).
		Select(hcmperartifact.FieldID, hcmperartifact.FieldFileID).Scan(ctx, &uses)
	if err != nil {
		return exportCleanupFailure("读取名册引用", err)
	}
	// 审批流程的文件关联按同一组文件标识一次读取。
	var flows []exportFlowUse
	err = tx.HcmFileRef.Query().Where(hcmfileref.FileIDIn(fileIDs...)).Select(hcmfileref.FieldFileID).Scan(ctx, &flows)
	if err != nil {
		return exportCleanupFailure("读取流程占用", err)
	}
	refs.shares, refs.flows = exportShares(uses), exportFlows(flows)
	return nil
}

// exportShares 统计每个底座文件被名册文件记录引用的次数。
func exportShares(uses []exportFileUse) map[int64]int {
	shares := make(map[int64]int, len(uses))
	for _, use := range uses {
		shares[use.FileID]++
	}
	return shares
}

// exportFlows 标记被审批流程文件关联占用的底座文件。
func exportFlows(flows []exportFlowUse) map[int64]bool {
	taken := make(map[int64]bool, len(flows))
	for _, flow := range flows {
		taken[flow.FileID] = true
	}
	return taken
}

// exportIndex 把批量读取的行按标识建立索引，缺失的标识保持为空。
func exportIndex[K comparable, V any](rows []V, key func(V) K) map[K]V {
	index := make(map[K]V, len(rows))
	for _, row := range rows {
		index[key(row)] = row
	}
	return index
}

// exportFileKeys 把文件标识收窄到平台正整数范围，越界标识不参与读取。
func exportFileKeys(ids []int64) []uint32 {
	keys := make([]uint32, 0, len(ids))
	for _, id := range ids {
		// 越界标识丢弃，避免转换后回绕到其他文件。
		if key := exportFileKey(id); key > 0 {
			keys = append(keys, key)
		}
	}
	return keys
}

// exportFileKey 返回平台范围内的文件标识，越界时返回零。
func exportFileKey(id int64) uint32 {
	if id <= 0 || id > math.MaxUint32 {
		return 0
	}
	return uint32(id)
}

// exportPageCursor 满页时以本页最大标识作为下一页游标，空页或不足一页返回零表示结束。
func exportPageCursor(rows []*ent.HcmPerArtifact) int64 {
	if len(rows) < exportCleanupBatch {
		return 0
	}
	return rows[len(rows)-1].ID
}

// exportCleanupItems 逐项核对候选，只收集通过核对的对象。
func exportCleanupItems(rows []*ent.HcmPerArtifact, refs *exportCleanupRefs) []exportCleanupObject {
	items := make([]exportCleanupObject, 0, len(rows))
	// 任何一项不符都保留原对象，不进入删除名单。
	for _, row := range rows {
		if item, ok := exportCleanupItem(row, refs); ok {
			items = append(items, item)
		}
	}
	return items
}

// exportCleanupItem 要求原批次属于本任务且与文件记录同企业同账套，并排除仍被其他引用共享的文件。
func exportCleanupItem(row *ent.HcmPerArtifact, refs *exportCleanupRefs) (exportCleanupObject, bool) {
	batch, stored := refs.batches[row.BatchID], refs.files[exportFileKey(row.FileID)]
	// 批次缺失、类型不符或跨企业账套时保留。
	if batch == nil || stored == nil || !slices.Contains(exportCleanupBatchKinds, batch.Kind) ||
		batch.TenantID != row.TenantID || batch.BookID != row.BookID {
		return exportCleanupObject{}, false
	}
	// 其他名册文件记录或审批流程仍引用同一文件时不得删除。
	if refs.shares[row.FileID] != 1 || refs.flows[row.FileID] {
		return exportCleanupObject{}, false
	}
	obj, ok := exportCleanupContent(row, batch, stored)
	return exportCleanupObject{id: row.ID, obj: obj}, ok
}

// exportCleanupContent 核对底座文件的标识、租户、所有者和本地提供方。
func exportCleanupContent(row *ent.HcmPerArtifact, batch *ent.HcmPerBatch, stored *ent.File) (MaterialObject, bool) {
	// 标识不符、已软删除或跨企业的底座记录不参与清理。
	if int64(stored.ID) != row.FileID || stored.DeletedAt != nil || stored.TenantID == nil || int64(*stored.TenantID) != row.TenantID {
		return MaterialObject{}, false
	}
	// 所有者必须是原批次的发起账号，存储必须是本地提供方。
	if stored.CreatedBy == nil || int64(*stored.CreatedBy) != batch.OwnerID || stored.Provider == nil || *stored.Provider != file.ProviderLocal {
		return MaterialObject{}, false
	}
	return exportCleanupMaterial(row, stored)
}

// exportCleanupMaterial 由文件记录还原受控物理对象，摘要一致且对象键保持受控形式才可删除。
func exportCleanupMaterial(row *ent.HcmPerArtifact, stored *ent.File) (MaterialObject, bool) {
	// 记录信息不完整或内容摘要与登记不一致时保留。
	if stored.FileGUID == nil || stored.ContentHash == nil || stored.Size == nil || stored.Extension == nil ||
		row.Digest == "" || *stored.ContentHash != row.Digest {
		return MaterialObject{}, false
	}
	obj := MaterialObject{Key: *stored.FileGUID, Version: row.FileVersion, Extension: *stored.Extension, Size: *stored.Size, Digest: row.Digest}
	// 对象键只接受受控形式，禁止由记录派生任意路径。
	return obj, traceText.MatchString(obj.Key)
}
