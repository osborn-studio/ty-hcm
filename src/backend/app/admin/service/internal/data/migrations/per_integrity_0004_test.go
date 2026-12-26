// 只验证兼容扩展和隔离试装，业务写入仍由后续切换统一控制。
package migrations

import (
	"cmp"
	"strings"
	"testing"
)

// TestPER0004RepeatedCatalog 两个独立模式分别在首装和重启后取得同一目录指纹。
func TestPER0004RepeatedCatalog(t *testing.T) {
	first := catalog0004Repeat(t)
	if catalog0004Repeat(t) != first {
		t.Fatal("两个独立模式结果不同")
	}
}

// catalog0004Repeat 在同一模式首次安装和重复安装后分别盘点。
func catalog0004Repeat(t *testing.T) string {
	var first string
	db := isolatedDB(t)
	for range 2 {
		orgInstall(t, db)
		inv, err := InspectPER(t.Context(), db)
		checkOK(t, err)
		t.Log("兼容目录指纹", inv.Fingerprint)
		// 目录可重复且不同于无扩展的原始版本。
		first = cmp.Or(first, inv.Fingerprint)
		if inv.Fingerprint != first || first == per0010TrustedFingerprint || len(first) != 64 {
			t.Fatal("目录不可复现")
		}
		if inv.Stage != "0010" {
			t.Error("扩展尚未核准")
		}
	}
	return first
}

// TestPER0004RegistrationUniqueness 排除另一条唯一键干扰，预发登记可暂时不对应具体原单。
func TestPER0004RegistrationUniqueness(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	requirePER0004RegistrationScope(t, db)
	add := func(id int, key string, doc any) error {
		return execPER0004(t, db, per0004RegistrationInsert, id, 1, key, "other", 1, 11, strings.Repeat("a", 64), doc, "VERIFIED")
	}
	// 分别只令登记号和原单号重复，空关联可出现多次。
	requirePER0004SQLState(t, add(12, "REG-SHARED", nil), "23505")
	requirePER0004SQLState(t, add(13, "NEW", 100), "23505")
	checkOK(t, add(14, "NEW", nil))
	checkOK(t, add(15, "NEWER", nil))
	expectState(t, db, "UPDATE hcm_per_registration SET alias_id=20 WHERE id=14", "23503")
}

// review0004Trial 复核对象及原命令均已在同一企业账套准备。
const review0004Trial = `INSERT INTO hcm_per_review(id,tenant_id,book_id,revision_id,kind,object_key,basis_digest,
 generation,state,member_id,binding_id,actor_key,command_id) VALUES (45,1,1,100,'CARD','card',repeat('b',64),1,'PENDING',31,31,'hr',100)`

// TestPER0004ReviewScope 复核记录必须指向本账套的真实修订，复核人及同名候选不可残缺。
func TestPER0004ReviewScope(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, review0004Trial)
	expectState(t, db, "UPDATE hcm_per_review SET revision_id=200", "23503")
	expectState(t, db, "UPDATE hcm_per_review SET member_id=21", "23503")
	expectState(t, db, "UPDATE hcm_per_review SET check_member_id=31", "23514")
	expectState(t, db, "UPDATE hcm_per_review SET kind='NAME'", "23514")
	// 任务池不能借用另一账套的复核行。
	const add = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,review_id,generation,member_id,binding_id,actor_key,source_key,basis_digest)
 VALUES(2,2,45,1,32,32,'hr','self',repeat('b',64))`
	expectState(t, db, add, "23503")
}

// TestPER0004EvidenceScope 追加记录必须保留原命令及账套，处置结果只能指向存在的证据。
func TestPER0004EvidenceScope(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, `INSERT INTO hcm_per_evidence(tenant_id,book_id,revision_id,event_key,edition,basis,digest,
 member_id,binding_id,actor_key,command_id) VALUES(1,1,100,'ACT',1,'{}',repeat('b',64),31,31,'hr',100)`)
	// 行仍在原账套中时不能认领其他企业的修订或命令。
	expectState(t, db, "UPDATE hcm_per_evidence SET revision_id=200", "23503")
	expectState(t, db, "UPDATE hcm_per_evidence SET command_id=42", "23503")
	expectState(t, db, "UPDATE hcm_per_evidence SET reply_to=1000", "23503")
}

// TestPER0004TrialRepeat 反复试装不重建已有手写约束，并继续拒绝越界引用。
func TestPER0004TrialRepeat(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	const find = "SELECT oid FROM pg_constraint WHERE conrelid='hcm_revision'::regclass AND conname='ux_per_revision_subject'"
	var first, last int64
	checkOK(t, db.QueryRowContext(t.Context(), find).Scan(&first))
	mustExec(t, db, perDocketReferences)
	checkOK(t, db.QueryRowContext(t.Context(), find).Scan(&last))
	// 已有约束对象和拒绝能力同时保持。
	if first != last {
		t.Fatal("重复试装替换已有约束")
	}
	requirePER0004RegistrationScope(t, db)
	expectState(t, db, "UPDATE hcm_per_registration SET issuer_member=21 WHERE id=10", "23503")
}

// TestPER0004PoolTarget 只有一个目标，按代次保留历史，同代同来源不得重复分派。
func TestPER0004PoolTarget(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	const add = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,task_id,review_id,generation,
 member_id,binding_id,actor_key,source_key,basis_digest) VALUES `
	const first = "(1,1,1,NULL,1,2,2,'user','self',repeat('a',64))"
	mustExec(t, db, add+first)
	expectState(t, db, add+first, "23505")
	// 关闭旧分派后可升代，丢失目标或重复指定两个目标都应被拒。
	mustExec(t, db, "UPDATE hcm_per_task_pool SET closed_at=now()")
	mustExec(t, db, add+"(1,1,1,NULL,2,2,2,'user','self',repeat('a',64))")
	expectState(t, db, "UPDATE hcm_per_task_pool SET task_id=NULL WHERE generation=1", "23514")
	expectState(t, db, "UPDATE hcm_per_task_pool SET review_id=1 WHERE generation=2", "23514")
}
