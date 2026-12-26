// PER 升级前目录盘点只读取 PostgreSQL 系统目录，不读取或修改业务行。
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// PERInventory 汇总当前模式的安装阶段和结构指纹。
type PERInventory struct {
	// Stage 区分空目录、完整 0010、0011 和可读残缺目录。
	Stage string
	// Fingerprint 是不含模式名、OID 和业务行的规范结构摘要。
	Fingerprint string
	// Tenants 预留给独立的企业明细盘点，本结构阶段保持为空。
	Tenants []PERTenantInventory
}

// InspectPER 在独立只读事务中盘点当前模式。
func InspectPER(ctx context.Context, db *sql.DB) (PERInventory, error) {
	if db == nil {
		return PERInventory{}, errors.New("缺少 PostgreSQL 连接")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PERInventory{}, fmt.Errorf("开始 PER 只读盘点事务: %w", err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 只有事务正常结束才能交付本次目录。
	inventory, err := inspectPER(ctx, tx)
	if err != nil {
		return PERInventory{}, err
	}
	if err = tx.Commit(); err != nil {
		return PERInventory{}, fmt.Errorf("提交 PER 只读盘点事务: %w", err)
	}
	return inventory, nil
}

// inspectPER 复用调用方事务，使目录结构与其他只读检查共享同一快照。
func inspectPER(ctx context.Context, tx *sql.Tx) (PERInventory, error) {
	if tx == nil {
		return PERInventory{}, errors.New("缺少 PostgreSQL 事务")
	}
	rows, err := readPERCatalog(ctx, tx)
	if err != nil {
		return PERInventory{}, err
	}
	// 未知非空结构按部分安装处置。
	fingerprint := fingerprintPERCatalog(rows)
	return PERInventory{Stage: perStage(len(rows), fingerprint), Fingerprint: fingerprint}, nil
}

// perStage 只接受实测登记过的完整版本。
func perStage(count int, fingerprint string) string {
	stage := "PARTIAL"
	if count == 0 {
		stage = "EMPTY"
	} else if fingerprint == per0011TrustedFingerprint || fingerprint == PERGuardFingerprint() {
		stage = "0011"
	} else if fingerprint == per0010TrustedFingerprint || fingerprint == per0004TrustedFingerprint ||
		fingerprint == per0005TrustedFingerprint || fingerprint == per0006TrustedFingerprint || fingerprint == per0007TrustedFingerprint {
		stage = "0010"
	}
	return stage
}

// readPERCatalog 单次读取并扫描全部规范目录行，避免逐对象查询。
func readPERCatalog(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, perCatalogQuery)
	if err != nil {
		return nil, fmt.Errorf("读取 PER 系统目录: %w", err)
	}
	defer cleanup.Finish(rows.Close)
	var items []string
	// 对象按目录查询的固定次序逐行归一。
	for rows.Next() {
		var item string
		if err = rows.Scan(&item); err != nil {
			return nil, fmt.Errorf("扫描 PER 系统目录: %w", err)
		}
		items = append(items, perCatalogText(item))
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("完成 PER 系统目录读取: %w", err)
	}
	return items, nil
}

// fingerprintPERCatalog 以长度前缀分隔目录行，输出稳定的小写 SHA-256。
func fingerprintPERCatalog(rows []string) string {
	digest := sha256.New()
	var size [8]byte
	for _, row := range rows {
		binary.BigEndian.PutUint64(size[:], uint64(len(row)))
		_, _ = digest.Write(size[:])
		_, _ = digest.Write([]byte(row))
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// perCatalogQuery 仅投影规范结构文本，所有排序键均与随机模式名和 OID 无关。
const perCatalogQuery = `WITH catalog(item) AS (
 SELECT 'table|'||c.relname||'|'||c.relkind::text||'|'||c.relrowsecurity||'|'||c.relforcerowsecurity||'|'
  ||(c.relowner=current_user::regrole)||'|'||coalesce(c.relacl::text,'')||'|'||c.relpersistence::text||'|'||coalesce(array_to_string(c.reloptions,','),'')
 FROM pg_class c
 WHERE c.relnamespace=current_schema()::regnamespace AND c.relkind IN ('r','p')
 UNION ALL
 -- 列序、授权、排序规则及默认表达式均影响结构。
 SELECT 'column|'||c.relname||'|'||a.attname||'|'||a.attnum||'|'||coalesce(a.attacl::text,'')||'|'
  ||a.attcollation::regcollation::text||'|'||format_type(a.atttypid,a.atttypmod)
  ||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'
  ||coalesce(replace(replace(pg_get_expr(d.adbin,d.adrelid),'"'||current_schema()||'".',''),current_schema()||'.',''),'')
 FROM pg_attribute a
 JOIN pg_class c ON c.oid=a.attrelid
 LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
 WHERE c.relnamespace=current_schema()::regnamespace AND c.relkind IN ('r','p')
  AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL
 -- 约束必须核对校验状态和实际定义。
 SELECT 'constraint|'||c.conname||'|'||c.contype::text||'|'||c.convalidated
  ||'|'||c.condeferrable||'|'||c.condeferred||'|'||coalesce(tc.relname,'')||'|'
  ||replace(replace(pg_get_constraintdef(c.oid,true),'"'||current_schema()||'".',''),current_schema()||'.','')
 FROM pg_constraint c
 LEFT JOIN pg_class tc ON tc.oid=c.conrelid
 WHERE c.connamespace=current_schema()::regnamespace
 UNION ALL
 SELECT 'index|'||ic.relname||'|'||tc.relname||'|'||i.indisunique||'|'||i.indisprimary
  ||'|'||i.indisexclusion||'|'||i.indimmediate||'|'||i.indisvalid||'|'||i.indisready||'|'
  -- 索引不仅要同名，还必须有效、就绪且谓词相同。
  ||replace(replace(pg_get_indexdef(i.indexrelid),'"'||current_schema()||'".',''),current_schema()||'.','')
 FROM pg_index i
 JOIN pg_class ic ON ic.oid=i.indexrelid
 JOIN pg_class tc ON tc.oid=i.indrelid
 WHERE tc.relnamespace=current_schema()::regnamespace
 UNION ALL
 SELECT 'trigger|'||t.tgname||'|'||c.relname||'|'||t.tgenabled::text||'|'
  ||replace(replace(pg_get_triggerdef(t.oid,true),'"'||current_schema()||'".',''),current_schema()||'.','')
 FROM pg_trigger t
 JOIN pg_class c ON c.oid=t.tgrelid
 WHERE c.relnamespace=current_schema()::regnamespace AND NOT t.tgisinternal
 UNION ALL
 -- 内部触发器名随 OID 改变。仅归档非正常启用状态，不把标识号写入摘要。
 SELECT 'internal|'||c.relname||'|'||coalesce(k.conname,'')||'|'||t.tgtype||'|'||t.tgenabled::text
 FROM pg_trigger t
 JOIN pg_class c ON c.oid=t.tgrelid
 LEFT JOIN pg_constraint k ON k.oid=t.tgconstraint
 WHERE c.relnamespace=current_schema()::regnamespace AND t.tgisinternal AND t.tgenabled<>'O'
 UNION ALL
 SELECT 'function|'||p.proname||'|'||p.prokind::text||'|'||p.provolatile::text||'|'||p.proisstrict
  ||'|'||p.prosecdef||'|'||l.lanname||'|'||pg_get_function_identity_arguments(p.oid)
  -- 对函数取定义及参数，不能只按名称比对。
  ||'|'||pg_get_function_result(p.oid)||'|'
  -- 仅移除反解声明开头的本模式限定名，正文内相同文本（包括字面量）必须参与比对。
  ||regexp_replace(pg_get_functiondef(p.oid),
    '^CREATE OR REPLACE FUNCTION ("([^"]|"")*"|[[:alnum:]_]+)\.', 'CREATE OR REPLACE FUNCTION ')
 FROM pg_proc p
 JOIN pg_language l ON l.oid=p.prolang
 WHERE p.pronamespace=current_schema()::regnamespace
 -- 非表对象也占用名称。序列取配置与依赖关系，不将递增中的业务值写进结构。
 UNION ALL
 SELECT 'other|'||c.relname||'|'||c.relkind::text||'|'||coalesce(c.relacl::text,'')||'|'
  ||(c.relowner=current_user::regrole)||'|'||case when c.relkind in ('v','m') then pg_get_viewdef(c.oid) else '' end
 FROM pg_class c WHERE c.relnamespace=current_schema()::regnamespace AND c.relkind NOT IN ('r','p','i','I')
 UNION ALL
 SELECT 'sequence|'||c.relname||'|'||s.seqtypid::regtype::text||'|'||s.seqstart||'|'||s.seqincrement||'|'
  ||s.seqmax||'|'||s.seqmin||'|'||s.seqcache||'|'||s.seqcycle||'|'||coalesce(t.relname,'')||'|'||coalesce(d.refobjsubid,0)
 FROM pg_sequence s JOIN pg_class c ON c.oid=s.seqrelid
 LEFT JOIN pg_depend d ON d.classid='pg_class'::regclass AND d.objid=c.oid AND d.deptype IN ('a','i')
 LEFT JOIN pg_class t ON t.oid=d.refobjid
 WHERE c.relnamespace=current_schema()::regnamespace
 -- 策略、枚举、域和扩展会改变访问语义或使空库安装产生冲突。
 UNION ALL
 SELECT 'policy|'||c.relname||'|'||p.polname||'|'||p.polcmd::text||'|'||p.polpermissive||'|'
  ||coalesce(pg_get_expr(p.polqual,p.polrelid),'')||'|'||coalesce(pg_get_expr(p.polwithcheck,p.polrelid),'')
 FROM pg_policy p JOIN pg_class c ON c.oid=p.polrelid
 WHERE c.relnamespace=current_schema()::regnamespace
 UNION ALL
 SELECT 'type|'||t.typname||'|'||t.typtype::text||'|'||t.typbasetype::regtype::text||'|'
  ||coalesce(e.enumlabel,'')||'|'||coalesce(e.enumsortorder::text,'')
 FROM pg_type t LEFT JOIN pg_enum e ON t.oid=e.enumtypid
 WHERE t.typnamespace=current_schema()::regnamespace AND t.typtype IN ('d','e','r','m')
 UNION ALL
 SELECT 'extension|'||extname||'|'||extversion FROM pg_extension WHERE extnamespace=current_schema()::regnamespace
)
SELECT item FROM catalog ORDER BY item COLLATE "C"`
