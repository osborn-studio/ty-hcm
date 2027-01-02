// 只在专库随机模式以 0009 的原脚本验证完整目录、政策和提交时检查。
package data

import (
	"database/sql"
	_ "embed"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// TestPER0032Guard 兼容三列键无法证明新切片可用，重启仍须认出完整保护。
func TestPER0032Guard(t *testing.T) {
	_, db := guardedSeats(t)
	reloadSeatGuard(t, db)
}

// reloadSeatGuard 官方重启路径须能重新确认全部数据和目录。
func reloadSeatGuard(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := migrations.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	// 实测目录，不能拿兼容期的成功冒充 0011。
	checked, err := migrations.InspectPER(t.Context(), db)
	if err != nil || checked.Stage != "0011" || checked.Fingerprint != migrations.PERGuardFingerprint() {
		t.Fatal("未装正式席位保护", checked.Stage, err)
	}
}

// 同步 0009 的表锁和引用检查，实际保护均取仓库原文件。
//
//go:embed migrations/per_install_lock.sql
var seatLockDDL string

// 存量引用核对。
//
//go:embed migrations/per_reference_check.sql
var seatReferenceDDL string

// 只允许原迁移升级席位键。
//
//go:embed migrations/0011_per_guard.sql
var seatKeyDDL string

// 政策版本保护。
//
//go:embed migrations/per_policy_guard.sql
var seatPolicyDDL string

// 首装时的单位和段排他。
//
//go:embed migrations/per_seat_exclusion.sql
var seatExclusionDDL string

// 同一版本的增量保护。
//
//go:embed migrations/per_increment_guard.sql
var seatIncrementDDL string

// 正式目录还包括退额与用工关系保护。
//
//go:embed migrations/per_seat_release.sql
var seatReleaseDDL string

// 关系轴使用同版生产脚本。
//
//go:embed migrations/per_relation_guard.sql
var seatRelationDDL string

// 月单发逐日补差按同一登记证据核验。
//
//go:embed migrations/per_paid_month.sql
var seatMonthDDL string

// 限核准的同工作多原单替代。
//
//go:embed migrations/per_recut_guard.sql
var seatRecutDDL string

// 已结束兼岗的整段免占在存量复查前安装。
//
//go:embed migrations/per_relation_return.sql
var seatReturnDDL string

// 保护增量全部生效后复查旧件。
//
//go:embed migrations/per_seat_review.sql
var seatReviewDDL string

// 历史保留。
//
//go:embed migrations/per_seat_guard.sql
var seatHistoryDDL string

// 实占、发号及切片归属。
//
//go:embed migrations/per_integrity_guard.sql
var seatIntegrityDDL string

// 合并后原卡归属的最后一层保护，与正式安装顺序一致。
//
//go:embed migrations/per_card_owner.sql
var seatCardOwnerDDL string

// 个人令牌表在第二步建立，排在全部保护之后。
//
//go:embed migrations/per_agent_token.sql
var seatTokenDDL string

// guardedSeats 仅用已有隔离夹具，在空白随机模式构造核准后目录。
func guardedSeats(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	c := staffDatabase(t)
	db := followupFixtureConn(t, c)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 在同一事务先复用已验收的四组依赖，提交前验证延迟约束。
	installSeatDDL(t, tx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	checked, err := migrations.InspectPER(t.Context(), db)
	if err != nil || checked.Stage != "0011" || checked.Fingerprint != migrations.PERGuardFingerprint() {
		t.Fatal("完整目录不符", checked.Stage, err)
	}
	return c, db
}

// installSeatDDL 按安装顺序逐份原样执行，后装保护覆盖兼容定义。
func installSeatDDL(t *testing.T, tx *sql.Tx) {
	t.Helper()
	run := seatDDLRunner(t, tx)
	for _, script := range []string{
		seatLockDDL, followupDocketDDL, followupMaterialDDL, followupPeriodDDL,
		followupActionDDL, seatReferenceDDL, seatKeyDDL, seatPolicyDDL,
		seatExclusionDDL, seatHistoryDDL, seatIntegrityDDL, seatIncrementDDL,
		seatReleaseDDL, seatRelationDDL, seatMonthDDL, seatRecutDDL,
		seatReturnDDL, seatReviewDDL, seatCardOwnerDDL, seatTokenDDL,
	} {
		run(script)
	}
	// 全部保护生效后统一检查延迟约束。
	run("SET CONSTRAINTS ALL IMMEDIATE")
}

// seatDDLRunner 在同一安装事务中装入一份固定脚本。
func seatDDLRunner(t *testing.T, tx *sql.Tx) func(string) {
	t.Helper()
	return func(script string) {
		t.Helper()
		if _, err := tx.ExecContext(t.Context(), script); err != nil {
			t.Fatal(err)
		}
	}
}
