// 核验同版重装保留检查及引用，目录或枚举被篡改必须原地拒绝。
package localdb

import (
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"testing"
)

// TestPER0003GuardIntegrity 复用已签清单，确认重装未删除后重建手写保护。
func TestPER0003GuardIntegrity(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("首次安装未完成")
	}
	// 把许可推进到已安装阶段，再对比原对象身份。
	p.Before = perRead(t, d)
	p.Restored = p.Before
	p.Created = p.Installed
	signPERPermit(t, p)
	ids := guardIDs(t, d)
	if err := d.Prepare(t.Context()); err != nil || ids != guardIDs(t, d) {
		t.Fatal("重装未保留原检查或外键")
	}
}

// guardIDs 核对真实检查和外键对象标识，避免同名替换冒充保留。
func guardIDs(t *testing.T, d *Database) string {
	t.Helper()
	var ids string
	err := d.db.QueryRowContext(t.Context(), `SELECT string_agg(oid::text,',' ORDER BY conname)
 FROM pg_constraint WHERE conrelid='hcm_per_batch'::regclass
 AND conname IN ('ck_per_batch','fk_per_batch_command') AND convalidated HAVING count(*)=2`).Scan(&ids)
	if err != nil {
		t.Fatal("缺少检查或外键")
	}
	return ids
}

// TestPER0003RejectCatalogMutation 分别移除手写约束、只改枚举值，要求拒绝发生在首次写之前。
func TestPER0003RejectCatalogMutation(t *testing.T) {
	for _, name := range []string{"删除检查", "替换允许枚举"} {
		t.Run(name, func(t *testing.T) {
			d := perInstallFixture(t)
			p := rehearsePER(t, d)
			signPERPermit(t, p)
			if err := d.Prepare(t.Context()); err != nil {
				t.Fatal("首次安装失败")
			}
			// 先记录完整基线，只损坏当前子例的检查约束。
			p.Before = perRead(t, d)
			p.Restored = p.Before
			p.Created = p.Installed
			damagePER(t, d, name)
			assertPERUnwritten(t, d, p)
		})
	}
}

// damagePER 只使用当前隔离库自行反解的检查定义，替换确定的一个枚举值。
func damagePER(t *testing.T, d *Database, name string) {
	t.Helper()
	sql := "ALTER TABLE hcm_per_batch DROP CONSTRAINT ck_per_batch"
	if name == "替换允许枚举" {
		// 沿用原定义，只替换一项允许值。
		sql = `DO $$ DECLARE original text; BEGIN
 SELECT pg_get_constraintdef(oid) INTO STRICT original FROM pg_constraint
 WHERE conrelid='hcm_per_batch'::regclass AND conname='ck_per_batch';
 IF position('RECEIVED' in original)=0 THEN RAISE EXCEPTION 'missing enum'; END IF;
 ALTER TABLE hcm_per_batch DROP CONSTRAINT ck_per_batch;
 EXECUTE format('ALTER TABLE hcm_per_batch ADD CONSTRAINT ck_per_batch %s',replace(original,'RECEIVED','UNLISTED'));
 END $$`
	}
	if _, err := d.db.ExecContext(t.Context(), sql); err != nil {
		t.Fatal("目录变化夹具未生效")
	}
}

// assertPERUnwritten 对比结构与对象版本，不能先修表再报告拒绝。
func assertPERUnwritten(t *testing.T, d *Database, p migrations.PERPermit) {
	t.Helper()
	signPERPermit(t, p)
	before := perRead(t, d)
	stamp := perObjectStamp(t, d)
	if before.Stage != "PARTIAL" || before.Fingerprint == p.Before.Fingerprint {
		t.Fatal("结构变化未识别")
	}
	// 拒绝后再次核对，防止先执行修复再返回失败。
	if d.Prepare(t.Context()) == nil {
		t.Fatal("错误放行已变化目录")
	}
	if perRead(t, d).Fingerprint != before.Fingerprint || perObjectStamp(t, d) != stamp {
		t.Fatal("拒绝前发生目录写入")
	}
}

// perObjectStamp 读取本模式所有表和约束的对象号、最后变更事务号。
func perObjectStamp(t *testing.T, d *Database) string {
	t.Helper()
	var stamp string
	err := d.db.QueryRowContext(t.Context(), `SELECT string_agg(item,',' ORDER BY item) FROM (
 SELECT 'c'||oid::text||':'||xmin::text AS item FROM pg_constraint WHERE connamespace=current_schema()::regnamespace
 UNION ALL SELECT 'r'||oid::text||':'||xmin::text FROM pg_class WHERE relnamespace=current_schema()::regnamespace) s`).Scan(&stamp)
	if err != nil {
		t.Fatal("无法核对对象版本")
	}
	return stamp
}
