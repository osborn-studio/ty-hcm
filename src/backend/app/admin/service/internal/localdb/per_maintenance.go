// 受控本机维护命令沿用启动时建立的同一连接池，不开放 HTTP 或通用查询接口。
package localdb

import "database/sql"

// MaintenanceSQL 只供 cmd/server 的显式维护命令复用现有迁移事务。
func (d *Database) MaintenanceSQL() *sql.DB {
	if d == nil {
		return nil
	}
	return d.db
}
