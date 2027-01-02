// Package snapshotread 让现有的加锁读取能在只读快照里完成。
//
// 网页读工作台时会顺带锁住控制行，数据库的只读事务不允许加锁。这里只对做了标记的读取去掉锁，
// 查询条件和权限判断不变；没有标记的读写一律照旧。
package snapshotread

import (
	"context"
	"reflect"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// snapshotKey 上下文里的只读标记。
type snapshotKey struct{}

// With 标记这次读取在只读快照里进行，快照本身已保证前后一致，不需要再加锁。
func With(ctx context.Context) context.Context {
	return context.WithValue(ctx, snapshotKey{}, true)
}

// Install 给数据库客户端装上处理，启动时调用一次。由它开出的事务同样有效。
func Install(db *ent.Client) {
	if db == nil {
		return
	}
	db.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if ctx.Value(snapshotKey{}) != nil {
				unlock(q)
			}
			return next.Query(ctx, q)
		})
	}))
}

// unlock 各类查询的 Modify 返回类型不同，没有共同接口，只能按名称调用。
// 追加的修改最后执行，所以能盖住前面任何一种写法加上的锁。
func unlock(q ent.Query) {
	modify := reflect.ValueOf(q).MethodByName("Modify")
	if modify.IsValid() {
		modify.Call([]reflect.Value{reflect.ValueOf(plainSelect)})
	}
}

// plainSelect 把加锁子句换成一个空格。其他数据库没有这种子句，不处理。
func plainSelect(s *sql.Selector) {
	if s.Dialect() == dialect.Postgres {
		s.For("", sql.WithLockClause(" "))
	}
}
