-- 0011 已锁表并核对完整起点。密钥查版、编号换版保护在同一事务生效。
CREATE INDEX IF NOT EXISTS ix_per_secret_key_version ON hcm_per_secret(tenant_id,item,key_version);

-- 与政策核准共用原收口依据。同日更正后，原指针不动，实际改挂最终生效版本。
CREATE OR REPLACE FUNCTION per_counter_successor(enterprise bigint,prior bigint,chosen bigint)
 RETURNS boolean LANGUAGE sql VOLATILE AS $guard$
 SELECT EXISTS (SELECT FROM hcm_per_policy p JOIN hcm_per_policy q
  ON (q.tenant_id,q.kind,q.policy_key,q.valid_from)=(p.tenant_id,p.kind,p.policy_key,p.valid_until)
  WHERE (p.tenant_id,p.id,q.id)=(enterprise,prior,chosen) AND p.kind='NUMBER'
   AND p.state IN ('LEGACY','CONFIRMED') AND q.state='CONFIRMED' AND q.closed_by IS NULL
   AND p.closed_by IS NOT NULL AND per_policy_follows(p,q)
   -- 原收口和最终核准均须由本事务完成，禁止事后改挂或改挂另一条链。
   AND p.xmin=pg_current_xact_id()::xid AND q.xmin=pg_current_xact_id()::xid)
$guard$;

-- 提交时检查该版本的全部计数器，升级与恢复在锁内复核所有企业。
CREATE OR REPLACE FUNCTION per_counter_current(enterprise bigint,policy_no bigint)
 RETURNS void LANGUAGE plpgsql VOLATILE AS $guard$
BEGIN
 IF EXISTS (SELECT FROM hcm_per_policy p JOIN hcm_per_counter c
  ON (c.tenant_id,c.policy_id)=(p.tenant_id,p.id)
  WHERE p.closed_by IS NOT NULL AND (enterprise IS NULL OR (p.tenant_id,p.id)=(enterprise,policy_no))) THEN
  RAISE EXCEPTION '计数器仍引用已收口的编号规则' USING ERRCODE='23514',CONSTRAINT='ck_per_counter_current';
 END IF;
END
$guard$;

-- 写入计数器已通过采用触发器锁定政策行。收口和计数器变更从两侧核对最终状态。
CREATE OR REPLACE FUNCTION per_counter_commit() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
 IF TG_TABLE_NAME='hcm_per_policy' THEN
  -- 固定快照可能漏掉锁定政策行前刚提交的计数器，不能据此认定已经全部改挂。
  IF current_setting('transaction_isolation')<>'read committed' THEN
   RAISE EXCEPTION '编号规则收口仅允许 READ COMMITTED 隔离级别' USING ERRCODE='23514',CONSTRAINT='ck_per_counter_isolation';
  END IF;
  PERFORM per_counter_current(NEW.tenant_id,NEW.id);
 ELSE
  PERFORM per_counter_current(NEW.tenant_id,NEW.policy_id);
 END IF;
 RETURN NULL;
END
$guard$;

-- 只限制编号规则的收口，不改变其他规则的隔离级别和待核流程。
DROP TRIGGER IF EXISTS tr_per_counter_closed ON hcm_per_policy;
CREATE CONSTRAINT TRIGGER tr_per_counter_closed AFTER UPDATE OF closed_by ON hcm_per_policy
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 WHEN (NEW.kind='NUMBER' AND NEW.closed_by IS NOT NULL AND OLD.closed_by IS NULL)
 EXECUTE FUNCTION per_counter_commit();

DROP TRIGGER IF EXISTS tr_per_counter_current ON hcm_per_counter;
CREATE CONSTRAINT TRIGGER tr_per_counter_current AFTER INSERT OR UPDATE OF policy_id ON hcm_per_counter
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_counter_commit();

-- 镜像恢复时触发器可能在数据之后才启用，不替用户猜测要采用的后继。
DO $installed$
BEGIN
 PERFORM per_counter_current(NULL,NULL);
END
$installed$;
