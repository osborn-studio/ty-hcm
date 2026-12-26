-- 原单或修订改动后，从原单一侧核实所有人事池化任务。首次安装亦在同一表锁内核对。
CREATE OR REPLACE FUNCTION per_pool_book(enterprise bigint, book bigint) RETURNS void LANGUAGE plpgsql AS $pool$
BEGIN
 IF EXISTS (SELECT FROM hcm_task t JOIN hcm_revision r
  ON (r.tenant_id,r.book_id,r.id)=(t.tenant_id,t.book_id,t.revision_id)
  JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id)=(r.tenant_id,r.book_id,r.case_id)
  WHERE (enterprise IS NULL OR (t.tenant_id,t.book_id)=(enterprise,book))
   AND t.pool_mode AND c.business_code IS DISTINCT FROM 'PER') THEN
  RAISE EXCEPTION '非人事待办不得使用任务池' USING ERRCODE='23514';
 END IF;
 -- 旧代关闭后保留。尚开放的分派必须指向同账套、同代的池化任务或核查。
 IF EXISTS (SELECT FROM hcm_per_task_pool p
  LEFT JOIN hcm_task t ON (t.tenant_id,t.book_id,t.id,t.generation)=(p.tenant_id,p.book_id,p.task_id,p.generation) AND t.pool_mode
  LEFT JOIN hcm_per_review r ON (r.tenant_id,r.book_id,r.id,r.generation)=(p.tenant_id,p.book_id,p.review_id,p.generation)
  WHERE (enterprise IS NULL OR (p.tenant_id,p.book_id)=(enterprise,book))
   AND p.closed_at IS NULL AND num_nonnulls(t.id,r.id)<>1) THEN
  RAISE EXCEPTION '开放分派与目标不符' USING ERRCODE='23503',CONSTRAINT='ck_per_active_pool';
 END IF;
END
$pool$;

-- 同一事务内允许先换代后关闭，检查以最终状态为准。
CREATE OR REPLACE FUNCTION per_pool_origin() RETURNS trigger LANGUAGE plpgsql AS $pool$
BEGIN
 PERFORM per_pool_book(OLD.tenant_id,OLD.book_id);
 RETURN NULL;
END
$pool$;

DROP TRIGGER IF EXISTS tr_per_pool_origin ON hcm_case;
CREATE CONSTRAINT TRIGGER tr_per_pool_origin AFTER UPDATE OF business_code ON hcm_case
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_pool_origin();
DROP TRIGGER IF EXISTS tr_per_pool_origin ON hcm_revision;
CREATE CONSTRAINT TRIGGER tr_per_pool_origin AFTER UPDATE OF case_id ON hcm_revision
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_pool_origin();
DROP TRIGGER IF EXISTS tr_per_pool_origin ON hcm_task;
CREATE CONSTRAINT TRIGGER tr_per_pool_origin AFTER UPDATE OF pool_mode,generation ON hcm_task
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_pool_origin();
DROP TRIGGER IF EXISTS tr_per_pool_origin ON hcm_per_review;
CREATE CONSTRAINT TRIGGER tr_per_pool_origin AFTER UPDATE OF generation ON hcm_per_review
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_pool_origin();

-- 与各组 per_check_actor 的成员、绑定列成对登记，统一批量核对，不能用其他角色补位。
CREATE OR REPLACE FUNCTION per_actor_pairs() RETURNS TABLE(enterprise bigint,member_no bigint,binding_no bigint)
 LANGUAGE sql STABLE AS $actors$
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_arrival UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_decision UNION ALL
 SELECT tenant_id::bigint,check_member_id::bigint,check_binding_id::bigint FROM hcm_per_decision UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_field_policy UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_note UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_stewardship UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_upload UNION ALL
 -- 原单、参与人及复核人都要回查其成员与账号绑定。
 SELECT tenant_id::bigint,owner_member::bigint,owner_binding_id::bigint FROM hcm_per_docket UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_involvement UNION ALL
 SELECT tenant_id::bigint,role_member_id::bigint,role_binding_id::bigint FROM hcm_per_involvement UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_review UNION ALL
 SELECT tenant_id::bigint,check_member_id::bigint,check_binding_id::bigint FROM hcm_per_review UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_task_pool UNION ALL
 SELECT tenant_id::bigint,member_id::bigint,binding_id::bigint FROM hcm_per_evidence
$actors$;

-- 账号、成员、绑定均须继续属于同一人，不以当前有效绑定替代历史绑定。
CREATE OR REPLACE FUNCTION per_actor_identity(enterprise_id bigint) RETURNS void LANGUAGE plpgsql AS $actors$
BEGIN
 IF EXISTS (SELECT FROM per_actor_pairs() a
  LEFT JOIN sys_memberships m ON (m.tenant_id,m.id)=(a.enterprise,a.member_no)
  LEFT JOIN sys_users u ON (u.tenant_id,u.id)=(a.enterprise,m.user_id)
  LEFT JOIN hcm_person_binding b ON (b.id,b.user_id)=(a.binding_no,u.id)
  WHERE (enterprise_id IS NULL OR a.enterprise=enterprise_id)
   AND a.member_no IS NOT NULL AND a.binding_no IS NOT NULL AND b.id IS NULL) THEN
  RAISE EXCEPTION '成员与绑定账号不一致' USING ERRCODE='23503',CONSTRAINT='ck_per_actor_identity';
 END IF;
END
$actors$;

CREATE OR REPLACE FUNCTION per_actor_origin() RETURNS trigger LANGUAGE plpgsql AS $actors$
BEGIN
 IF TG_TABLE_NAME='hcm_person_binding' THEN
  -- 绑定无企业列，另复核政策双人依据，避免原账号或人员键被合并。
  PERFORM per_actor_identity(NULL);
  IF EXISTS (SELECT FROM hcm_per_policy p WHERE OLD.id IN (p.maker_binding_id,p.checker_binding_id)
   AND NOT per_policy_record(p)) THEN
   RAISE EXCEPTION '政策双人依据不再独立' USING ERRCODE='23514';
  END IF;
 ELSE
  PERFORM per_actor_identity(OLD.tenant_id);
 END IF;
 RETURN NULL;
END
$actors$;

DROP TRIGGER IF EXISTS tr_per_actor_origin ON sys_memberships;
CREATE CONSTRAINT TRIGGER tr_per_actor_origin AFTER UPDATE OF tenant_id,id,user_id OR DELETE ON sys_memberships
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_actor_origin();
DROP TRIGGER IF EXISTS tr_per_actor_origin ON sys_users;
CREATE CONSTRAINT TRIGGER tr_per_actor_origin AFTER UPDATE OF tenant_id,id OR DELETE ON sys_users
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_actor_origin();
DROP TRIGGER IF EXISTS tr_per_actor_origin ON hcm_person_binding;
CREATE CONSTRAINT TRIGGER tr_per_actor_origin AFTER UPDATE OF id,user_id,person_key OR DELETE ON hcm_person_binding
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_actor_origin();

-- 计数器与已核号段共用下限。永久编号没有号段时只受既有的单调性保护。
CREATE OR REPLACE FUNCTION per_series_floor(enterprise bigint, counter_no bigint) RETURNS void LANGUAGE plpgsql AS $sequence$
BEGIN
 IF EXISTS (SELECT FROM hcm_per_counter c JOIN hcm_per_policy p ON (p.tenant_id,p.id)=(c.tenant_id,c.policy_id)
  LEFT JOIN hcm_per_series s ON (s.tenant_id,s.counter_id)=(c.tenant_id,c.id)
  WHERE (enterprise IS NULL OR (c.tenant_id,c.id)=(enterprise,counter_no))
   AND (p.kind<>'NUMBER' OR s.verified_max<c.next_value-1)) THEN
  RAISE EXCEPTION '编号政策或号段核准水位不符' USING ERRCODE='23514',CONSTRAINT='ck_per_series_floor';
 END IF;
END
$sequence$;

CREATE OR REPLACE FUNCTION per_counter_origin() RETURNS trigger LANGUAGE plpgsql AS $sequence$
BEGIN
 PERFORM per_series_floor(NEW.tenant_id,NEW.id);
 RETURN NULL;
END
$sequence$;

DROP TRIGGER IF EXISTS tr_per_counter_origin ON hcm_per_counter;
CREATE CONSTRAINT TRIGGER tr_per_counter_origin AFTER UPDATE OF next_value ON hcm_per_counter
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_counter_origin();

-- 签发片已禁止更新。其工作主号、待遇期间与任职雇佣也不能反向失配。
CREATE OR REPLACE FUNCTION per_slice_versions(enterprise bigint) RETURNS void LANGUAGE plpgsql AS $scope$
BEGIN
 IF EXISTS (SELECT FROM hcm_per_slice_proof b
  JOIN hcm_per_slice s ON (s.tenant_id,s.book_id,s.id)=(b.tenant_id,b.book_id,b.slice_id)
  JOIN hcm_per_segment g ON (g.tenant_id,g.id)=(b.tenant_id,s.segment_id)
  JOIN hcm_per_staff_use u ON (u.tenant_id,u.id)=(b.tenant_id,b.use_id)
  JOIN hcm_per_pay p ON (p.tenant_id,p.id)=(b.tenant_id,b.pay_id)
  -- 全库复核和任职变更反查遵守相同的工作归属与期间要求。
  WHERE (enterprise IS NULL OR b.tenant_id=enterprise) AND
   (u.role<>'WORK' OR u.employment_id IS DISTINCT FROM g.employment_id OR p.employment_id<>g.employment_id
    OR NOT daterange(s.from_day,s.until_day,'[)') <@ daterange(u.valid_from,u.valid_until,'[)')
    OR NOT daterange(s.from_day,s.until_day,'[)') <@ daterange(p.valid_from,p.valid_until,'[)'))) THEN
  RAISE EXCEPTION '签发依据与工作或期间不符' USING ERRCODE='23514',CONSTRAINT='ck_per_slice_scope';
 END IF;
END
$scope$;

CREATE OR REPLACE FUNCTION per_slice_origin() RETURNS trigger LANGUAGE plpgsql AS $scope$
BEGIN
 PERFORM per_slice_versions(OLD.tenant_id);
 RETURN NULL;
END
$scope$;

DROP TRIGGER IF EXISTS tr_per_slice_origin ON hcm_per_staff_use;
CREATE CONSTRAINT TRIGGER tr_per_slice_origin AFTER UPDATE OF employment_id,role,valid_from,valid_until ON hcm_per_staff_use
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_slice_origin();
DROP TRIGGER IF EXISTS tr_per_slice_origin ON hcm_per_pay;
CREATE CONSTRAINT TRIGGER tr_per_slice_origin AFTER UPDATE OF employment_id,valid_from,valid_until ON hcm_per_pay
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_slice_origin();
DROP TRIGGER IF EXISTS tr_per_slice_origin ON hcm_per_segment;
CREATE CONSTRAINT TRIGGER tr_per_slice_origin AFTER UPDATE OF employment_id ON hcm_per_segment
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_slice_origin();

-- 触发器未随数据恢复时，外键齐全仍可能出现错人、错代、错号、越期和不连续的前件。
DO $facts$
BEGIN
 PERFORM per_pool_book(NULL,NULL);
 PERFORM per_actor_identity(NULL);
 PERFORM per_series_floor(NULL,NULL);
 PERFORM per_slice_versions(NULL);
 PERFORM per_action_chain(f) FROM hcm_per_followup f;
 -- 同一对象在密封资料、人员档案和查阅记录中最多有一名已知主体。
 IF EXISTS (SELECT FROM (
  SELECT tenant_id,id AS secret_id,person_id FROM hcm_per_secret
  UNION ALL SELECT tenant_id,secret_id,person_id FROM hcm_per_profile
  UNION ALL SELECT tenant_id,secret_id,person_id FROM hcm_per_view_log) a
  WHERE secret_id IS NOT NULL GROUP BY tenant_id,secret_id HAVING min(person_id)<>max(person_id)) THEN
  RAISE EXCEPTION '密封资料归属冲突' USING ERRCODE='23503',CONSTRAINT='ck_per_material_owner';
 END IF;
 -- 号主和号段的公司在写入后不可变，装载时仍须核对。
 IF EXISTS (SELECT FROM hcm_per_number_hold h
  JOIN hcm_per_staff_owner o ON (o.tenant_id,o.id)=(h.tenant_id,h.owner_id)
  JOIN hcm_per_series s ON (s.tenant_id,s.id)=(h.tenant_id,h.series_id) WHERE o.company_key<>s.company_key) THEN
  RAISE EXCEPTION '号码归属公司不符' USING ERRCODE='23514',CONSTRAINT='ck_per_hold_company';
 END IF;
END
$facts$;
