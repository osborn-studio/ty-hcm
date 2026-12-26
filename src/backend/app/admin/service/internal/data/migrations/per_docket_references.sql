-- 单个事务块完成整组试装，末尾以约束触发器标明成功，不删除既有手写外键。
DO $per_trial$
BEGIN
 IF EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_task'::regclass AND tgname='per_pool_revision' AND tgenabled='O') THEN
  RETURN;
 END IF;
-- 兼容期只在隔离验证时安装，合并各组保护前不开放写入。
ALTER TABLE hcm_per_docket
 ADD CONSTRAINT fk_per_docket_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
 ADD CONSTRAINT fk_per_docket_case FOREIGN KEY (tenant_id,book_id,case_id,revision_id)
 REFERENCES hcm_revision(tenant_id,book_id,case_id,id) DEFERRABLE INITIALLY DEFERRED,
 ADD CONSTRAINT fk_per_docket_root FOREIGN KEY (tenant_id,book_id,root_case_id) REFERENCES hcm_case(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_docket_parent FOREIGN KEY (tenant_id,book_id,parent_revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_docket_person FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id),
 ADD CONSTRAINT fk_per_docket_work FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
 ADD CONSTRAINT fk_per_docket_binding FOREIGN KEY (owner_binding_id) REFERENCES hcm_person_binding(id);
-- 操作命令允许企业级，实际办理必须归属同一账套和同单修订。
ALTER TABLE hcm_per_involvement
 ADD CONSTRAINT fk_per_involve_case FOREIGN KEY (tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
 ADD CONSTRAINT fk_per_involve_root FOREIGN KEY (tenant_id,book_id,root_case_id) REFERENCES hcm_case(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_involve_command FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
 ADD CONSTRAINT fk_per_involve_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
 ADD CONSTRAINT fk_per_involve_role FOREIGN KEY (role_binding_id) REFERENCES hcm_person_binding(id);
-- 排他记录按企业生效，同企业的其他原单也不得冒用该修订。
ALTER TABLE hcm_revision ADD CONSTRAINT ux_per_revision_subject UNIQUE (tenant_id,case_id,id);
ALTER TABLE hcm_per_exclusion
 ADD CONSTRAINT fk_per_exclusion_tenant FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
 ADD CONSTRAINT fk_per_exclusion_revision FOREIGN KEY (tenant_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,case_id,id);
-- 登记须关联合格企业及原单，未建立人员绑定时允许为空。
CREATE UNIQUE INDEX IF NOT EXISTS ux_per_member_tenant ON sys_memberships(tenant_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_per_credential_tenant ON sys_user_credentials(tenant_id,id,user_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_per_case_tenant ON hcm_case(tenant_id,id);
ALTER TABLE hcm_per_registration
 ADD CONSTRAINT fk_per_reg_book FOREIGN KEY (tenant_id,issue_book_id) REFERENCES hcm_book(tenant_id,id),
 ADD CONSTRAINT fk_per_reg_member FOREIGN KEY (tenant_id,issuer_member) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_reg_case FOREIGN KEY (tenant_id,case_id) REFERENCES hcm_case(tenant_id,id),
 ADD CONSTRAINT fk_per_reg_alias FOREIGN KEY (tenant_id,alias_id) REFERENCES hcm_per_registration(tenant_id,id);
-- 入口绑定和成员必须与账号一致，发行记录须绑定同一租户下的凭据。
-- 只有同一登记下的原单可作为本人入口。预发尚无原单时不创建入口。
ALTER TABLE hcm_per_registration
 ADD CONSTRAINT ux_per_reg_case_owner UNIQUE (tenant_id,case_id,id),
 ADD CONSTRAINT fk_per_reg_policy FOREIGN KEY (tenant_id,template_id) REFERENCES hcm_per_policy(tenant_id,id);
ALTER TABLE hcm_per_entry_access
 ADD CONSTRAINT fk_per_entry_case FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_entry_reg FOREIGN KEY (tenant_id,case_id,registration_id) REFERENCES hcm_per_registration(tenant_id,case_id,id),
 ADD CONSTRAINT fk_per_entry_user FOREIGN KEY (tenant_id,user_id) REFERENCES sys_users(tenant_id,id),
 ADD CONSTRAINT fk_per_entry_member FOREIGN KEY (tenant_id,member_id,user_id) REFERENCES sys_memberships(tenant_id,id,user_id),
 ADD CONSTRAINT fk_per_entry_binding FOREIGN KEY (binding_id,user_id) REFERENCES hcm_person_binding(id,user_id);
ALTER TABLE hcm_per_activation
 ADD CONSTRAINT fk_per_act_cred FOREIGN KEY (tenant_id,credential_id,user_id) REFERENCES sys_user_credentials(tenant_id,id,user_id),
 ADD CONSTRAINT fk_per_act_user FOREIGN KEY (tenant_id,user_id) REFERENCES sys_users(tenant_id,id),
 ADD CONSTRAINT fk_per_act_command FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
 ADD CONSTRAINT fk_per_act_operator FOREIGN KEY (tenant_id,operator_id) REFERENCES sys_users(tenant_id,id);
-- 同一张表保留原有指定人语义。只有池化的待办可待领取，决定时同时写回三项身份和处置人。
ALTER TABLE hcm_task DROP CONSTRAINT ck_hcm_task_check,
 ADD CONSTRAINT ck_hcm_task_check CHECK (
 id>0 AND version>0 AND generation>0 AND step_no>0 AND state IN ('OPEN','BLOCKED','APPROVED','RETURNED','CLOSED')
 AND (principal_member_id IS NULL OR principal_member_id BETWEEN 1 AND 4294967295)
 AND (assignee_member_id IS NULL OR assignee_member_id BETWEEN 1 AND 4294967295)
 AND (handled_by IS NULL OR handled_by BETWEEN 1 AND 4294967295)
 AND (state <> 'RETURNED' OR NULLIF(btrim(reason),'') IS NOT NULL)
 AND CASE WHEN NOT pool_mode THEN state <> 'OPEN' OR num_nonnulls(principal_member_id,assignee_member_id,assignee_binding_id)=3
 WHEN state='OPEN' THEN num_nonnulls(principal_member_id,assignee_member_id,assignee_binding_id)=0
 WHEN state IN ('APPROVED','RETURNED') THEN handled_by IS NOT NULL AND handled_at IS NOT NULL
 AND num_nonnulls(principal_member_id,assignee_member_id,assignee_binding_id)=3
 ELSE num_nonnulls(principal_member_id,assignee_member_id,assignee_binding_id) IN (0,3) END);
-- 只从修订和原单核定业务类型，不依赖请求提供的类型标志。
CREATE FUNCTION per_require_pool_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT FROM hcm_revision r JOIN hcm_case c
 ON (r.tenant_id,r.book_id,r.case_id)=(c.tenant_id,c.book_id,c.id)
 WHERE (r.tenant_id,r.book_id,r.id)=(NEW.tenant_id,NEW.book_id,NEW.revision_id)
 AND c.business_code='PER' FOR SHARE OF r,c) THEN
  RAISE EXCEPTION '任务池须引用人事修订' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END $$;
-- 核查和逐版证据只允许指向本账套的修订，命令可在本企业内跨账套办理。
ALTER TABLE hcm_per_evidence
 ADD CONSTRAINT fk_per_proof_revision FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_proof_command FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
 ADD CONSTRAINT fk_per_proof_member FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_proof_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
 ADD CONSTRAINT fk_per_proof_reply FOREIGN KEY (tenant_id,book_id,reply_to) REFERENCES hcm_per_evidence(tenant_id,book_id,id);
ALTER TABLE hcm_per_review
 ADD CONSTRAINT fk_per_review_revision FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_review_proof FOREIGN KEY (tenant_id,book_id,proof_id) REFERENCES hcm_per_evidence(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_review_candidate FOREIGN KEY (tenant_id,candidate_id) REFERENCES hcm_per_person(tenant_id,id),
 ADD CONSTRAINT fk_per_review_command FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
 ADD CONSTRAINT fk_per_review_member FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_review_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
 -- 复核身份整组提供，代理人可以为空。同名行必须保留候选组和摘要。
 ADD CONSTRAINT fk_per_check_command FOREIGN KEY (tenant_id,check_command_id) REFERENCES hcm_command(tenant_id,id),
 ADD CONSTRAINT fk_per_check_member FOREIGN KEY (tenant_id,check_member_id) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_check_binding FOREIGN KEY (check_binding_id) REFERENCES hcm_person_binding(id),
 ADD CONSTRAINT ck_per_review_actor CHECK (
 (num_nonnulls(check_member_id,check_binding_id,check_actor_key,check_command_id)=4) OR
 (num_nonnulls(check_member_id,check_binding_id,check_actor_key,check_command_id,check_principal_key)=0)),
 ADD CONSTRAINT ck_per_review_candidate CHECK (kind<>'NAME' OR num_nonnulls(candidate_id,match_epoch,set_digest)=3);
-- 同一待办不可跨账套分派。
ALTER TABLE hcm_per_task_pool
 ADD CONSTRAINT fk_per_pool_review FOREIGN KEY (tenant_id,book_id,review_id) REFERENCES hcm_per_review(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_pool_task FOREIGN KEY (tenant_id,book_id,task_id) REFERENCES hcm_task(tenant_id,book_id,id),
 ADD CONSTRAINT fk_per_pool_member FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_pool_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id);

ALTER TABLE hcm_per_docket
 ADD CONSTRAINT fk_per_docket_org FOREIGN KEY (tenant_id,org_id) REFERENCES sys_org_units(tenant_id,id),
 ADD CONSTRAINT fk_per_docket_other FOREIGN KEY (tenant_id,other_org_id) REFERENCES sys_org_units(tenant_id,id),
 ADD CONSTRAINT fk_per_docket_owner FOREIGN KEY (tenant_id,owner_member) REFERENCES sys_memberships(tenant_id,id);
ALTER TABLE hcm_per_involvement
 ADD CONSTRAINT fk_per_involve_member FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
 ADD CONSTRAINT fk_per_involve_role_member FOREIGN KEY (tenant_id,role_member_id) REFERENCES sys_memberships(tenant_id,id);
-- 完整复核人身份出现时，记录人和复核人双方均须按实际自然人及代理人回避。
ALTER TABLE hcm_per_review ADD CONSTRAINT ck_per_check_independent CHECK (
 check_actor_key IS NULL OR NOT (ARRAY[actor_key,principal_key] && ARRAY[check_actor_key,check_principal_key]));
-- 绑定没有企业列，必须经账号和成员验证归属，不使用当前绑定覆盖历史关系。
CREATE FUNCTION per_check_actor() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 row_data jsonb := to_jsonb(NEW);
 member_no bigint := (row_data ->> TG_ARGV[0])::bigint;
 binding_no bigint := (row_data ->> TG_ARGV[1])::bigint;
BEGIN
 IF member_no IS NOT NULL AND binding_no IS NOT NULL AND NOT EXISTS (
  SELECT FROM sys_memberships m JOIN hcm_person_binding b ON b.user_id=m.user_id
  JOIN sys_users u ON (u.tenant_id,u.id)=(m.tenant_id,m.user_id)
  WHERE m.tenant_id=NEW.tenant_id AND m.id=member_no AND b.id=binding_no FOR SHARE OF m,b,u) THEN
  RAISE EXCEPTION '办理成员与绑定账号不一致' USING ERRCODE='23503';
 END IF;
 RETURN NEW;
END $$;
-- 每种角色单独核实，不能拿另一角色的有效绑定替代。
CREATE TRIGGER per_docket_owner_member BEFORE INSERT OR UPDATE OF tenant_id,owner_member,owner_binding_id ON hcm_per_docket
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('owner_member','owner_binding_id');
CREATE TRIGGER per_involvement_member_id BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_involvement
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
CREATE TRIGGER per_involvement_role_member_id BEFORE INSERT OR UPDATE OF tenant_id,role_member_id,role_binding_id ON hcm_per_involvement
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('role_member_id','role_binding_id');
CREATE TRIGGER per_review_member_id BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_review
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
CREATE TRIGGER per_review_check_member_id BEFORE INSERT OR UPDATE OF tenant_id,check_member_id,check_binding_id ON hcm_per_review
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('check_member_id','check_binding_id');
CREATE TRIGGER per_task_pool_member_id BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_task_pool
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
CREATE TRIGGER per_evidence_member_id BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_evidence
 FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
-- 新分派和重新启用均须对应当代目标，旧代关闭后仍保留当时代次。
CREATE FUNCTION per_check_pool_generation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.task_id IS NOT NULL AND NOT EXISTS (SELECT FROM hcm_task t
  WHERE (t.tenant_id,t.book_id,t.id,t.generation)=(NEW.tenant_id,NEW.book_id,NEW.task_id,NEW.generation) AND t.pool_mode FOR SHARE) THEN
  RAISE EXCEPTION '待办目标或代次不符' USING ERRCODE='23503';
 END IF;
 IF NEW.review_id IS NOT NULL AND NOT EXISTS (SELECT FROM hcm_per_review r
  WHERE (r.tenant_id,r.book_id,r.id,r.generation)=(NEW.tenant_id,NEW.book_id,NEW.review_id,NEW.generation) FOR SHARE) THEN
  RAISE EXCEPTION '核查目标或代次不符' USING ERRCODE='23503';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER per_pool_generation BEFORE INSERT OR UPDATE ON hcm_per_task_pool
 FOR EACH ROW WHEN (NEW.closed_at IS NULL) EXECUTE FUNCTION per_check_pool_generation();
CREATE CONSTRAINT TRIGGER per_pool_revision AFTER INSERT OR UPDATE ON hcm_task
 DEFERRABLE INITIALLY IMMEDIATE FOR EACH ROW WHEN (NEW.pool_mode) EXECUTE FUNCTION per_require_pool_revision();
END $per_trial$;
