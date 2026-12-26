// 冻结检查按整批企业核旧账。复用试算的固定 SQL，业务值仅通过数组绑定。
package migrations

import (
	"context"
	"database/sql"
	"os"
	"strings"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
)

// guardGaps 在同一语句的每个关联子查询中使用当前企业，不对外传递业务值。
const guardGaps = `SELECT EXISTS (
 SELECT FROM unnest($1::bigint[]) AS scope9(company)
 CROSS JOIN LATERAL (` + staffGapsQuery8 + `) AS h(roster,owner,uses,accepts,water)
 WHERE h.roster+h.owner+h.uses+h.accepts+h.water>0
 OR EXISTS (` + sourceRows8 + `)
 OR EXISTS (SELECT FROM hcm_per_handoff WHERE tenant_id=$1 AND format_code='LEGACY')
 -- 岗位、容量、已占和预约分别验证，不能互相抵消。
 OR (` + workAccessGaps8 + `)>0 OR (` + workParticipantGaps8 + `)>0
 OR (` + workReservationGaps8 + `)>0 OR (` + workPostGaps8 + `)>0
 OR (` + workCapacityGaps8 + `)>0 OR (` + workDailyGaps8 + `)>0 OR (` + workSeats8 + `)>0
)`

// clearGuard 检查所有已盘点企业，任何一个来源无法核实都不安装。
func (p PERPermit) clearGuard(ctx context.Context, tx *sql.Tx) bool {
	ids := make([]int64, len(p.Before.Tenants))
	for i, row := range p.Before.Tenants {
		ids[i] = row.Tenant
	}
	// 旧账的切换试算仅做一次。重启仍须阻断从旧备份恢复的原件。
	if p.Before.Stage == "0011" {
		return noRestoredFiles(ctx, tx, ids)
	}
	// 仅替换内层固定 SQL 的企业占位符，唯一外部参数仍为绑定数组。
	head, tail, ok := strings.Cut(guardGaps, "CROSS JOIN LATERAL")
	query := head + "CROSS JOIN LATERAL" + strings.ReplaceAll(tail, "$1", "scope9.company")
	var gaps bool
	if !ok || tx.QueryRowContext(ctx, query, pq.Array(ids)).Scan(&gaps) != nil || gaps {
		return false
	}
	return noRestoredFiles(ctx, tx, ids)
}

// noRestoredFiles 与旧件试算共用物理检查。只执行一次集合查询，不读取文件内容。
func noRestoredFiles(ctx context.Context, tx *sql.Tx, ids []int64) bool {
	const prefix = `SELECT path FROM unnest($1::bigint[]) AS scope9(company) CROSS JOIN LATERAL (`
	rows, err := tx.QueryContext(ctx, prefix+strings.ReplaceAll(retiredObjects8, "$1", "scope9.company")+") AS old(path)", pq.Array(ids))
	if err != nil {
		return false
	}
	defer cleanup.Finish(rows.Close)
	f := archiveFile8{root: os.Getenv("PLAT_PER_MATERIAL_DIR")}
	// 恢复清单中任何一件旧材料重新出现，必须先复清。
	for rows.Next() {
		if rows.Scan(&f.key) != nil || ctx.Err() != nil || !f.absent() {
			return false
		}
	}
	return rows.Err() == nil
}
