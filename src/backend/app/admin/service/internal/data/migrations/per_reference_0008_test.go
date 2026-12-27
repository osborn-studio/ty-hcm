// 用原格式核对切换前的纯引用，正文、未知结构和缺少凭据的材料不得放行。
package migrations

import (
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// checkCutover8 同一只读事务内，分企业试算与正式安装的总判定必须一致。
func checkCutover8(t *testing.T, db *sql.DB, want map[string]int64) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	got, err := trialGaps8(t.Context(), tx, 1)
	checkOK(t, err)
	if !maps.Equal(got, want) {
		t.Errorf("试算差异 %v，期望 %v", got, want)
	}
	// 走正式切换使用的多企业集合语句，避免只修复试算。
	p := PERPermit{Before: PERInventory{Stage: "0010", Tenants: []PERTenantInventory{{Tenant: 1}, {Tenant: 2}}}}
	if p.clearGuard(t.Context(), tx) != (len(want) == 0) {
		t.Error("正式切换判定与预期不符")
	}
}

// referenceDraft8 与手工入职首稿相同的八个字段，绑定、来源、门店及版本均可回查。
const referenceDraft8 = `UPDATE hcm_revision SET form_version='1',subject_key='store',
 payload=jsonb_build_object('Owner','A','Store','store','Object','a','Key','row-1','Version','1',
 'Digest',repeat('a',64),'Segment',repeat('S',26),'Data','{}'::jsonb) WHERE id=1`

// TestPER0008References 同一稿从缺来源到已核，再分别加入未知字段及个人资料。
func TestPER0008References(t *testing.T) {
	db := perRevisionDB(t)
	mustExec(t, db, referenceDraft8)
	gap := map[string]int64{"IMMUTABLE": 1}
	checkCutover8(t, db, gap)
	mustExec(t, db, `INSERT INTO hcm_per_policy(tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from)
 VALUES (1,'APPROVAL','row-1',1,jsonb_build_object('bookId','1','store','store','company','one','fileDigest',repeat('a',64),
 'tracking',repeat('T',26),'owner','A','domain','manual','matchRule','match','numberRule','number'),
 'approval',repeat('b',64),'2026-01-01')`)
	checkCutover8(t, db, nil)
	// 同版本既不能夹带其他键，也不能将已填写的资料当成纯引用。
	mustExec(t, db, `UPDATE hcm_revision SET payload=payload||'{"extra":1}'::jsonb WHERE id=1`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_revision SET payload=(payload-'extra')||'{"Data":{"name":"合成"}}'::jsonb WHERE id=1`)
	checkCutover8(t, db, gap)
}

// referenceExport8 原清单键、版本和摘要均来自同一批次，已到期。
const referenceExport8 = `INSERT INTO hcm_per_batch(id,tenant_id,book_id,command_id,owner_id,binding_id,kind,scope_digest,
 snapshot_version,criteria,digest,state,created_at,expires_at,finished_at)
 VALUES(71,1,1,1,1,1,'EXPORT',repeat('a',64),1,jsonb_build_object('version',1,'sourceRef',repeat('A',26),
 'sourceVersion',repeat('B',26),'criteriaDigest',repeat('c',64),'authorization',repeat('d',64),
 'scope',repeat('a',64),'columns',repeat('e',64),'dependencies',repeat('f',64)),repeat('a',64),
 'COMPLETED','2020-01-01','2020-01-02','2020-01-01')`

// cleanedManifest8 清单只关联原批，不再持有可下载的文件。
const cleanedManifest8 = `INSERT INTO files(id,tenant_id,provider,file_guid,content_hash,size,created_by,extension)
 VALUES(27,1,'LOCAL',repeat('A',26),repeat('c',64),123,1,'json');
 INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,expires_at,created_at)
 VALUES(81,1,1,71,'MANIFEST',27,repeat('B',26),repeat('c',64),jsonb_build_object('version',1,'count',1,
 'authorization',repeat('d',64),'dependencies',repeat('e',64)),'READY','2020-01-02','2020-01-01');
 UPDATE hcm_per_artifact SET state='CLEANED',version=version+1 WHERE id=81`

// TestPER0008ReferencesExport 清理状态、文件定位信息和实际缺失必须同时成立。
func TestPER0008ReferencesExport(t *testing.T) {
	db := perRevisionDB(t)
	seedPERAudit(t, db)
	root := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", root)
	mustExec(t, db, referenceExport8)
	gap := map[string]int64{"BATCH": 1}
	checkCutover8(t, db, gap)
	mustExec(t, db, cleanedManifest8)
	checkCutover8(t, db, nil)
	// 旧备份恢复后文件重新出现，或同一文件键的摘要改变，均不得切换。
	path := filepath.Join(root, "AAAAAAAAAAAAAAAAAAAAAAAAAA")
	checkOK(t, os.WriteFile(path, []byte("synthetic"), 0600))
	checkCutover8(t, db, map[string]int64{"RESTORE": 1})
	checkOK(t, os.Remove(path))
	mustExec(t, db, `UPDATE files SET content_hash=repeat('d',64) WHERE id=27`)
	checkCutover8(t, db, gap)
}
