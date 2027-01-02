// Package reconcile 比较同一隔离副本的稳定编号及完整行摘要，供切换和回退演练复用。
package reconcile

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"

	"entgo.io/ent/dialect"
	builder "entgo.io/ent/dialect/sql"
	physical "entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmagenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// Key 使用物理表名和稳定主键定位差异，不带身份资料或凭据。
type Key struct {
	Table string // Ent 生成的表名
	ID    int64  // 原始编号
}

// Snapshot 只保留隔离模式和不可逆摘要，不能作为数据还原载荷。
type Snapshot struct {
	conflicts []Key          // 分配或目录归属冲突
	pending   []Key          // 在途和待处理对象
	schema    string         // 临时模式
	rows      map[Key]string // 每行独立摘要
}

// 随机模式与 localdb.OpenTest 的命名约定一致。
var testName = regexp.MustCompile("^plat_[a-z2-7]{26}$")

// Capture 把模式核验、记录和状态读取固定在同一 PostgreSQL 只读快照。
func Capture(ctx context.Context, client *ent.Client) (Snapshot, error) {
	if client == nil {
		return Snapshot{}, errors.New("缺少隔离数据库客户端")
	}
	tx, err := client.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	// 读取失败不能被解释为无差异。
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	return captureTx(ctx, tx.Client())
}

// captureTx 复核物理模式，读取数据、目录归属和有效及预约分配的覆盖情况。
func captureTx(ctx context.Context, db *ent.Client) (Snapshot, error) {
	name, err := scope(ctx, db)
	if err != nil {
		return Snapshot{}, err
	}
	snap, err := read(ctx, db, name)
	// 任一子查询失败，均不得返回可放行的部分快照。
	if err != nil {
		return Snapshot{}, err
	}
	snap.conflicts, err = conflicts(ctx, db)
	if err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

// scope 限制到本机测试专库的随机模式，空库或未识别的模式拒绝冻结。
func scope(ctx context.Context, db *ent.Client) (string, error) {
	name, err := db.Tenant.Query().Limit(1).Modify(func(s *builder.Selector) {
		s.Select().AppendSelectExpr(builder.Raw("CASE WHEN current_database()='plat_test' THEN current_schema() ELSE '' END"))
	}).String(ctx)
	// 无法确定目标时拒绝下一步。
	if err != nil {
		return "", err
	}
	if !testName.MatchString(name) {
		return "", errors.New("只支持专用隔离模式")
	}
	return name, nil
}

// record 是批量读取结果，数值主键不经过 JSON 浮点转换。
type record struct {
	Pending bool   // 是否尚需人工或外部核实
	Source  string // 物理表
	ID      int64  // 行标识
	Digest  string // 整行摘要
}

// read 对所有生成表发起一条合并查询，表名和主键均来自编译时 Ent 元数据。
func read(ctx context.Context, db *ent.Client, name string) (Snapshot, error) {
	var records []record
	later, err := laterTables(ctx, db, name)
	if err != nil {
		return Snapshot{}, err
	}
	query, err := allRows(name, later)
	if err != nil {
		return Snapshot{}, err
	}
	// 将敏感值留在 PostgreSQL，应用只读取定位键和摘要。
	err = db.Tenant.Query().Modify(func(s *builder.Selector) {
		s.Select("source", "id", "digest", "pending").From(query.As("facts"))
	}).Scan(ctx, &records)
	if err != nil {
		return Snapshot{}, err
	}
	return collect(name, records), nil
}

// collect 按主键存储数据摘要，在途事实独立排序。
func collect(name string, records []record) Snapshot {
	out := Snapshot{schema: name, rows: make(map[Key]string, len(records))}
	// 记录的对应关系由稳定主键决定，与数据库扫描顺序无关。
	for _, r := range records {
		k := Key{r.Source, r.ID}
		out.rows[k] = r.Digest
		if r.Pending {
			out.pending = append(out.pending, k)
		}
	}
	sortKeys(out.pending)
	return out
}

// laterTables 列出这个库还没有建的表。只认第二步安装才建的令牌表，其他表缺了仍然报错。
func laterTables(ctx context.Context, db *ent.Client, schema string) (map[string]bool, error) {
	table := hcmagenttoken.Table
	found, err := db.Tenant.Query().Limit(1).Modify(func(s *builder.Selector) {
		s.Select().AppendSelectExpr(builder.ExprFunc(func(b *builder.Builder) {
			b.WriteString("CASE WHEN to_regclass(").Arg(schema + "." + table).WriteString(") IS NULL THEN 0 ELSE 1 END")
		}))
	}).Int(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]bool{table: found == 0}, nil
}

// allRows 仅生成查询，不在循环中访问数据库。
func allRows(schema string, later map[string]bool) (*builder.Selector, error) {
	var union *builder.Selector
	tables := slices.DeleteFunc(slices.Clone(migrate.Tables), func(one *physical.Table) bool { return later[one.Name] })
	for _, table := range tables {
		// 新增复合主键表须先补齐定位规则，不允许遗漏。
		if len(table.PrimaryKey) != 1 {
			return nil, errors.New("存在未配置的复合主键")
		}
		next := tableRows(schema, table.Name, table.PrimaryKey[0].Name)
		// 第一张表用作查询主体，其余表合并保留原始记录。
		if union == nil {
			union = next
		} else {
			union.UnionAll(next)
		}
	}
	if union == nil {
		return nil, errors.New("缺少对账表清单")
	}
	return union, nil
}

// tableRows 统一采用 PostgreSQL 的 jsonb 字段顺序，包含软删除、版本和时间戳。
func tableRows(schema, table, key string) *builder.Selector {
	b := builder.Dialect(dialect.Postgres)
	source := b.Table(table).Schema(schema).As("src")
	// 固定表达式，表名作为参数值返回，物理标识由 Ent 正确引用。
	return b.Select().From(source).
		AppendSelectExprAs(builder.ExprFunc(func(b *builder.Builder) { b.Arg(table) }), "source").
		AppendSelectExprAs(builder.ExprFunc(func(b *builder.Builder) { b.Ident(source.C(key)) }), "id").
		AppendSelectExprAs(builder.Raw("encode(sha256(convert_to(to_jsonb(src)::text,'UTF8')),'hex')"), "digest").
		AppendSelectExprAs(unresolved(table), "pending")
}

// unresolved 在同一快照中标出结果未明的请求、执行和未结审批，不尝试重发。
func unresolved(table string) builder.Querier {
	switch table {
	case "hcm_command":
		return builder.Raw("src.outcome <> 'COMPLETED'")
	case "hcm_execution":
		return builder.Raw("src.state NOT IN ('APPLIED','TERMINATED')")
	case "hcm_task":
		return builder.Raw("src.state IN ('OPEN','BLOCKED')")
	case "hcm_revision":
		return builder.Raw("src.approval_state IN ('PENDING','BLOCKED')")
	default:
		return builder.Raw("FALSE")
	}
}
