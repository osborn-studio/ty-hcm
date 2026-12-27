// 人事导出临时文件到期后分页清理：先删除受控物理对象，再登记已清理状态。
package perstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	// 清理只依赖统一事务回滚、文件谓词和受控拒绝原因。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportCleanupBatch 单页最多锁定的候选记录数，避免一次占用过多行锁。
const exportCleanupBatch = 100

// exportCleanupPages 单次清理最多推进的页数，余下对象留给下一轮。
const exportCleanupPages = 20

// exportCleanupDone 已清理状态只保留记录与元数据，不再提供下载。
const exportCleanupDone = "CLEANED"

// exportCleanupKinds 只有名册与清单属于本任务的临时文件，来源和报告不在其列。
var exportCleanupKinds = []string{"ROSTER", "MANIFEST"}

// exportCleanupBatchKinds 只有导出与工资批次属于本任务。
var exportCleanupBatchKinds = []string{"EXPORT", "PAYROLL"}

// exportCleanupStates 临时文件只有就绪和失效两种可清理状态。
var exportCleanupStates = []string{"READY", "INVALID"}

// exportCleanupScan 单页处理所依赖的资源与条件。
type exportCleanupScan struct {
	root   *os.Root  // 已确认可用的私有材料根
	at     time.Time // 本次判定到期的时刻
	cursor int64     // 上一页末尾的记录标识
}

// exportCleanupError 只向日志暴露失败环节和原因类型，原始原因仅供程序判断。
type exportCleanupError struct {
	stage string // 失败环节
	cause error  // 原始原因
}

// Error 不输出文件键、路径或数据库信息。
func (e *exportCleanupError) Error() string {
	return fmt.Sprintf("人事导出到期清理失败：%s（%T）", e.stage, e.cause)
}

// Unwrap 保留原始原因，供调用方判断是否因取消或超时结束。
func (e *exportCleanupError) Unwrap() error { return e.cause }

// exportCleanupFailure 按环节包装失败原因。
func exportCleanupFailure(stage string, cause error) error {
	return &exportCleanupError{stage: stage, cause: cause}
}

// CleanExpiredExports 分页清理已到期的临时名册与清单，返回本次实际删除并登记的件数。
func CleanExpiredExports(ctx context.Context, db *ent.Client, at time.Time) (int, error) {
	// 缺少客户端或判定时刻时不做任何处理。
	if db == nil || at.IsZero() {
		return 0, exportCleanupFailure("清理参数", roles.ErrInvalid)
	}
	// 材料库不可用时整轮不处理，更不能把任何对象记为已清理。
	root, err := materialRoot()
	if err != nil {
		return 0, exportCleanupFailure("打开材料库", err)
	}
	defer cleanup.Finish(root.Close)
	return cleanExportPages(ctx, db, &exportCleanupScan{root: root, at: at})
}

// cleanExportPages 用递增游标逐页清理，单次调用最多推进有限页数。
func cleanExportPages(ctx context.Context, db *ent.Client, scan *exportCleanupScan) (int, error) {
	total, failure := 0, error(nil)
	// 游标跳过本页被保留的对象，避免它们长期占用后续名额。
	for page := 0; page < exportCleanupPages; page++ {
		count, next, err := cleanExportPage(ctx, db, *scan)
		total, failure = total+count, errors.Join(failure, err)
		// 游标归零表示已到末尾或本页事务失败，余下对象留给下一轮。
		if next == 0 {
			break
		}
		scan.cursor = next
	}
	return total, failure
}

// exportCleanupDue 只选中明确到期、尚未清理且没有归档引用的临时名册与清单。
func exportCleanupDue(at time.Time) []predicate.HcmPerArtifact {
	return []predicate.HcmPerArtifact{hcmperartifact.KindIn(exportCleanupKinds...), hcmperartifact.StateIn(exportCleanupStates...),
		hcmperartifact.ArchiveRefIsNil(), hcmperartifact.ExpiresAtNotNil(), hcmperartifact.ExpiresAtLTE(at)}
}

// eraseVerifiedMaterial 证卡密文只复用导出的普通文件和摘要校验，不套用导出到期规则。
// 会话对象锁覆盖核对及删除。始终操作已打开的同一材料根，不重新解析目录配置。
func eraseVerifiedMaterial(ctx context.Context, root *os.Root, obj MaterialObject) error {
	if err := exportObjectVerified(root, obj); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := root.Remove(obj.Key)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
