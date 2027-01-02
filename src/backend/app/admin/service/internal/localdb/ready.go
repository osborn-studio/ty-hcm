// 就绪检查只确认连接可用，不读取业务数据。
package localdb

import (
	"context"
	"errors"
)

// errNotOpen 句柄没有连接池，不能当作可用。
var errNotOpen = errors.New("数据库尚未打开")

// Ready 确认数据库可用。返回的驱动错误可能含连接信息，调用方只能记录类型。
func (d *Database) Ready(ctx context.Context) error {
	if d == nil || d.db == nil {
		return errNotOpen
	}
	return d.db.PingContext(ctx)
}
