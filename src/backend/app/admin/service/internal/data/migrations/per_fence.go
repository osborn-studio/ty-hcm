// 旧写者和消费者停用后必须复核数据库实际登录资格和已有会话。
package migrations

import (
	"context"
	"database/sql"
	"github.com/lib/pq"
)

// PERFence 由受控许可声明安装范围，不能替代数据库实时校验。
type PERFence struct {
	Installer string   // 独立安装身份
	Retired   []string // 所有旧写入和消费身份
	Version   string   // 允许的安装版本
	Frozen    bool     // 部署端已阻断旧程序重启
	InFlight  int64    // 仍未核清的外部处理租约
}

// perFenceState 通过一次只读查询检查实际角色与旧会话，缺失角色不能冒充已停用。
const perFenceState = `WITH retired AS (SELECT unnest($2::text[]) AS actor)
SELECT current_user=session_user AND session_user=$1
 -- 数据库管理身份由独立部署层隔离，业务登录者即使漏列也不得持有写权限。
 AND NOT EXISTS (
 SELECT FROM pg_roles actor
 WHERE NOT actor.rolsuper AND actor.rolname<>session_user
 -- NOLOGIN 和撤销 CONNECT 只阻止新连接。漏列但仍能写入的会话也要拦截。
 AND ((actor.rolcanlogin AND has_database_privilege(actor.oid,current_database(),'CONNECT'))
  OR EXISTS (SELECT FROM pg_stat_activity a WHERE a.usesysid=actor.oid AND a.datname=current_database()))
 AND (has_schema_privilege(actor.oid,current_schema(),'CREATE') OR EXISTS (
  SELECT FROM pg_class c WHERE c.relnamespace=current_schema()::regnamespace AND c.relkind IN ('r','p')
  AND has_table_privilege(actor.oid,c.oid,'INSERT,UPDATE,DELETE,TRUNCATE')
 )))

 AND NOT EXISTS (
  SELECT FROM retired x LEFT JOIN pg_roles r ON r.rolname::text=x.actor
  WHERE r.oid IS NULL OR r.rolcanlogin OR r.rolname=session_user
    OR EXISTS(SELECT FROM pg_stat_activity a WHERE a.usesysid=r.oid)
 )`

// VerifyPERFence 禁止空名单、角色替换、版本不符、旧进程可登录或租约状态不清的安装。
func VerifyPERFence(ctx context.Context, db *sql.DB, f PERFence) error {
	if db == nil {
		return errPERGate
	}
	return checkPERFence(ctx, db, f, "0010")
}

// checkPERFence 对调用方指定的单一阶段检查身份，目标切换复用当前锁表事务。
func checkPERFence(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, f PERFence, stage string) error {
	if !f.Frozen || f.InFlight != 0 || f.Version != stage || f.Installer == "" || len(f.Retired) == 0 {
		return errPERGate
	}
	var allowed bool
	if err := db.QueryRowContext(ctx, perFenceState, f.Installer, pq.Array(f.Retired)).Scan(&allowed); err != nil || !allowed {
		return errPERGate
	}
	return nil
}
