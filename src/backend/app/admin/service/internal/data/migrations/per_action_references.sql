-- 报到和交接约束仅在隔离模式试装。
-- 真实归属以同单复合键核对，报到无需先创建雇佣关系。
DO $source$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_arrival'::regclass AND conname='fk_arrival_case') THEN RETURN; END IF;
 ALTER TABLE hcm_per_arrival
  ADD CONSTRAINT fk_arrival_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_arrival_case FOREIGN KEY(tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_arrival_member FOREIGN KEY(tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_arrival_binding FOREIGN KEY(binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_arrival_command FOREIGN KEY(tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT fk_arrival_lock FOREIGN KEY(tenant_id,book_id,lock_id) REFERENCES hcm_per_period_lock(tenant_id,book_id,id),
  ADD CONSTRAINT fk_arrival_reason FOREIGN KEY(tenant_id,reason_ref) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT ux_arrival_episode UNIQUE(tenant_id,book_id,case_id,episode_key,id),
  ADD CONSTRAINT ck_arrival_real CHECK(fact_no>0 AND prior_id IS DISTINCT FROM id
   AND (kind<>'INSPECT' OR (actual_day IS NOT NULL AND inspected_at IS NOT NULL)));
 ALTER TABLE hcm_per_arrival ADD CONSTRAINT fk_arrival_prior FOREIGN KEY(tenant_id,book_id,case_id,episode_key,prior_id)
  REFERENCES hcm_per_arrival(tenant_id,book_id,case_id,episode_key,id);
 CREATE TRIGGER per_arrival_member BEFORE INSERT ON hcm_per_arrival FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 CREATE TRIGGER per_arrival_history BEFORE UPDATE OR DELETE ON hcm_per_arrival FOR EACH ROW EXECUTE FUNCTION per_material_history();
 -- 工作和报到投递分开，人工跟进不允许挂交接单。
 ALTER TABLE hcm_per_followup
  ADD CONSTRAINT fk_followup_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_followup_case FOREIGN KEY(tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_followup_work FOREIGN KEY(tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
  ADD CONSTRAINT fk_followup_arrival FOREIGN KEY(tenant_id,book_id,case_id,episode_key,arrival_id) REFERENCES hcm_per_arrival(tenant_id,book_id,case_id,episode_key,id),
  ADD CONSTRAINT fk_followup_owner FOREIGN KEY(tenant_id,owner_member) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_followup_prior FOREIGN KEY(tenant_id,prior_id) REFERENCES hcm_per_followup(tenant_id,id),
  ADD CONSTRAINT fk_followup_reason FOREIGN KEY(tenant_id,reason_ref) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT ck_followup_route CHECK((arrival_id IS NOT NULL OR employment_id IS NOT NULL)
   AND (routing='WORK' AND employment_id IS NOT NULL AND handoff_id IS NOT NULL
     OR routing='ARRIVAL' AND arrival_id IS NOT NULL AND employment_id IS NULL AND handoff_id IS NULL
     OR routing='MANUAL' AND handoff_id IS NULL)
   AND edition>0 AND (edition=1)=(prior_id IS NULL) AND prior_id IS DISTINCT FROM id
   AND (until_day IS NULL OR (from_day IS NOT NULL AND from_day<until_day)));
 -- 同目标回执与重试绑定，后台不能换载荷或换号。
 ALTER TABLE hcm_per_delivery
  ADD CONSTRAINT fk_delivery_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_delivery_revision FOREIGN KEY(tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_delivery_command FOREIGN KEY(tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id),
  ADD CONSTRAINT fk_delivery_followup FOREIGN KEY(tenant_id,book_id,followup_id) REFERENCES hcm_per_followup(tenant_id,book_id,id) DEFERRABLE INITIALLY DEFERRED,
  ADD CONSTRAINT ck_delivery_owner CHECK(attempt>=0 AND (kind<>'HANDOFF' OR followup_id IS NOT NULL));
 CREATE FUNCTION per_delivery_guard() RETURNS trigger LANGUAGE plpgsql AS $guard$
 BEGIN
  IF TG_OP='DELETE' OR (to_jsonb(OLD)-ARRAY['version','updated_at','state','attempt','lease_until','next_at','receipt_ref','receipt_key'])
     IS DISTINCT FROM (to_jsonb(NEW)-ARRAY['version','updated_at','state','attempt','lease_until','next_at','receipt_ref','receipt_key'])
     OR NEW.attempt<OLD.attempt OR (OLD.receipt_key IS NOT NULL AND NEW.receipt_key IS DISTINCT FROM OLD.receipt_key)
     OR (OLD.receipt_ref IS NOT NULL AND NEW.receipt_ref IS DISTINCT FROM OLD.receipt_ref) THEN
    RAISE EXCEPTION '投递来源或已收回执不可重写' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $guard$;
 CREATE TRIGGER per_delivery_keep BEFORE UPDATE OR DELETE ON hcm_per_delivery FOR EACH ROW EXECUTE FUNCTION per_delivery_guard();
END $source$;
-- 工作交接、事项、投递在同一事务提交时核对，允许三表按任意顺序落库。
DO $links$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='fk_handoff_item') THEN RETURN; END IF;
 ALTER TABLE hcm_per_followup ADD CONSTRAINT fk_followup_handoff FOREIGN KEY(tenant_id,book_id,handoff_id)
  REFERENCES hcm_per_handoff(tenant_id,book_id,id) DEFERRABLE INITIALLY DEFERRED;
 ALTER TABLE hcm_per_handoff
  ADD CONSTRAINT fk_handoff_item FOREIGN KEY(tenant_id,book_id,followup_id) REFERENCES hcm_per_followup(tenant_id,book_id,id) DEFERRABLE INITIALLY DEFERRED,
  ADD CONSTRAINT fk_handoff_paid FOREIGN KEY(tenant_id,book_id,paid_basis_id) REFERENCES hcm_per_handoff(tenant_id,book_id,id),
  ADD CONSTRAINT ck_handoff_format CHECK(format_code='LEGACY' AND followup_id IS NULL AND paid_basis_id IS NULL
    OR format_code='PER_DAY' AND employment_id IS NOT NULL AND followup_id IS NOT NULL AND (kind='ADJUST')=(paid_basis_id IS NOT NULL));
 ALTER TABLE hcm_per_evidence ADD CONSTRAINT fk_evidence_followup FOREIGN KEY(tenant_id,book_id,followup_id)
  REFERENCES hcm_per_followup(tenant_id,book_id,id) DEFERRABLE INITIALLY DEFERRED;
 ALTER TABLE hcm_per_hold ADD CONSTRAINT fk_hold_followup FOREIGN KEY(tenant_id,followup_id) REFERENCES hcm_per_followup(tenant_id,id);
 -- 事项版次与交接前件各自追溯，不把中间人工办理误认成交接。
 CREATE FUNCTION per_action_chain(f hcm_per_followup) RETURNS void LANGUAGE plpgsql AS $fn$
 DECLARE h hcm_per_handoff; d hcm_per_delivery; previous bigint;
 BEGIN
  IF f.prior_id IS NOT NULL AND NOT EXISTS(SELECT FROM hcm_per_followup p WHERE
    (p.tenant_id,p.id,p.episode_key,p.company_key,p.subject_key,p.origin_line_key,p.kind,p.item_key,p.edition+1)=
    (f.tenant_id,f.prior_id,f.episode_key,f.company_key,f.subject_key,f.origin_line_key,f.kind,f.item_key,f.edition)
    AND p.from_day IS NOT DISTINCT FROM f.from_day AND p.superseded_at IS NOT NULL) THEN
   RAISE EXCEPTION '更正未衔接同一明细的前一版' USING ERRCODE='23514';
  END IF;
  IF (f.superseded_at IS NOT NULL) <> EXISTS (SELECT FROM hcm_per_followup p WHERE p.tenant_id=f.tenant_id AND p.prior_id=f.id) THEN
   RAISE EXCEPTION '同一明细必有现行版本' USING ERRCODE='23514';
  END IF;
  SELECT * INTO d FROM hcm_per_delivery WHERE tenant_id=f.tenant_id AND followup_id=f.id AND kind='HANDOFF';
  SELECT * INTO h FROM hcm_per_handoff WHERE tenant_id=f.tenant_id AND followup_id=f.id;
  IF (f.routing<>'MANUAL')<>(d.id IS NOT NULL) OR (f.routing='WORK')<>(h.id IS NOT NULL)
   OR (d.id IS NOT NULL AND (d.book_id,d.revision_id,d.instruction_key) IS DISTINCT FROM (f.book_id,f.revision_id,'PF7.'||f.id)) THEN
   RAISE EXCEPTION '事项去向和投递不符' USING ERRCODE='23514';
  END IF;
  IF f.routing<>'WORK' THEN RETURN; END IF;
  IF (h.id,h.book_id,h.revision_id,h.employment_id,h.instruction_key,h.source_item,h.period_key)
    IS DISTINCT FROM (f.handoff_id,f.book_id,f.revision_id,f.employment_id,d.instruction_key,'FR7.'||f.id,
      coalesce(to_char(f.from_day,'"D"YYYYMMDD'),'NONE'))
    OR (h.state='CONFIRMED' AND (d.state<>'SUCCESS' OR d.receipt_key IS NULL)) THEN
   RAISE EXCEPTION '逐日交接来源或回执不符' USING ERRCODE='23514';
  END IF;
  -- 更正前件取最近同一工作和当地日的已确认交接，不能重复沿用首笔。
  SELECT p.id INTO previous FROM hcm_per_followup q JOIN hcm_per_handoff p ON p.id=q.handoff_id
   WHERE (q.tenant_id,q.book_id,q.employment_id,q.episode_key,q.kind,q.item_key) =
         (f.tenant_id,f.book_id,f.employment_id,f.episode_key,f.kind,f.item_key)
    AND q.from_day IS NOT DISTINCT FROM f.from_day AND q.edition<f.edition AND p.state='CONFIRMED' AND p.format_code='PER_DAY'
   ORDER BY q.edition DESC LIMIT 1;
  IF h.prior_id IS DISTINCT FROM previous THEN
   RAISE EXCEPTION '交接前件不连续' USING ERRCODE='23514';
  END IF;
  IF h.kind='ADJUST' AND NOT EXISTS(SELECT FROM hcm_per_handoff p WHERE p.id=h.paid_basis_id AND p.kind='PAID'
    AND p.state='CONFIRMED' AND p.employment_id=h.employment_id AND p.period_key=h.period_key) THEN
   RAISE EXCEPTION '未指向同日实际单发依据' USING ERRCODE='23514';
  END IF;
 END $fn$;
 CREATE FUNCTION per_action_link() RETURNS trigger LANGUAGE plpgsql AS $fn$
 DECLARE f hcm_per_followup; key_id bigint;
 BEGIN
  -- 上一版改写、末版移除都要回查关联的相邻事项。
  IF TG_TABLE_NAME='hcm_per_followup' AND TG_OP<>'INSERT' THEN
   PERFORM per_action_chain(q) FROM hcm_per_followup q
    WHERE q.tenant_id=OLD.tenant_id AND (q.id=OLD.prior_id OR q.prior_id=OLD.id);
  ELSIF TG_TABLE_NAME='hcm_per_handoff' AND TG_OP<>'INSERT' THEN
   PERFORM per_action_chain(q) FROM hcm_per_followup q
    WHERE q.tenant_id=OLD.tenant_id AND (q.id=OLD.followup_id OR q.employment_id=OLD.employment_id);
  END IF;
  -- 删除只需复查旧链，新增与变更还要复查最终事项。
  IF TG_OP='DELETE' THEN RETURN NULL; END IF;
  IF TG_TABLE_NAME='hcm_per_followup' THEN key_id:=NEW.id; ELSE key_id:=NEW.followup_id; END IF;
  IF key_id IS NOT NULL THEN
   SELECT * INTO STRICT f FROM hcm_per_followup WHERE tenant_id=NEW.tenant_id AND id=key_id;
   PERFORM per_action_chain(f);
  END IF;
  RETURN NULL;
 END $fn$;
 CREATE CONSTRAINT TRIGGER per_action_item AFTER INSERT OR UPDATE OR DELETE ON hcm_per_followup
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_action_link();
 CREATE CONSTRAINT TRIGGER per_action_transfer AFTER INSERT OR UPDATE OR DELETE ON hcm_per_handoff
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_action_link();
 CREATE CONSTRAINT TRIGGER per_action_dispatch AFTER INSERT OR UPDATE ON hcm_per_delivery
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_action_link();
END $links$;
-- 授权行必须仍是原账套的同一项工作来源，独立来源不可伪造链接。
DO $scope$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_grant_basis'::regclass AND conname='fk_basis7_link') THEN RETURN; END IF;
 ALTER TABLE hcm_per_access_link ADD CONSTRAINT ux_link7_origin UNIQUE(tenant_id,book_id,grant_row_id,id);
 ALTER TABLE hcm_per_grant_basis
  ADD CONSTRAINT fk_basis7_link FOREIGN KEY(tenant_id,book_id,grant_row_id,access_link_id)
   REFERENCES hcm_per_access_link(tenant_id,book_id,grant_row_id,id),
  ADD CONSTRAINT fk_basis7_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_basis7_binding FOREIGN KEY(binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT ck_basis7_link CHECK((state='WORK' AND access_link_id IS NOT NULL
   OR state='INDEPENDENT' AND access_link_id IS NULL OR state='PENDING')
   AND (end_at IS NULL OR start_at<end_at));
 -- 调整的实际执行与原执行业务键分别去重。
 ALTER TABLE hcm_per_instruction
  ADD CONSTRAINT fk_instruction_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_instruction_exec FOREIGN KEY(tenant_id,book_id,execution_id) REFERENCES hcm_execution(tenant_id,book_id,id),
  ADD CONSTRAINT fk_instruction_amend FOREIGN KEY(tenant_id,book_id,amend_id) REFERENCES hcm_execution(tenant_id,book_id,id),
  ADD CONSTRAINT fk_instruction_check FOREIGN KEY(tenant_id,book_id,inspection_id) REFERENCES hcm_per_arrival(tenant_id,book_id,id),
  ADD CONSTRAINT fk_instruction_block FOREIGN KEY(tenant_id,book_id,current_block_id) REFERENCES hcm_per_evidence(tenant_id,book_id,id),
  ADD CONSTRAINT ck_instruction_generation CHECK(generation>0 AND execution_id IS DISTINCT FROM amend_id);
 -- 同一雇佣的历次截止都必须能回查本账批准与提交身份。
 ALTER TABLE hcm_per_exit_current
  ADD CONSTRAINT fk_exit_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_exit_job FOREIGN KEY(tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
  ADD CONSTRAINT fk_exit_revision FOREIGN KEY(tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_exit_approval FOREIGN KEY(tenant_id,book_id,approval_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_exit_submit FOREIGN KEY(submit_binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT ux_exit_prior UNIQUE(tenant_id,book_id,employment_id,id),
  ADD CONSTRAINT ck_exit_generation CHECK(cutoff_epoch>0 AND prior_id IS DISTINCT FROM id);
 ALTER TABLE hcm_per_exit_current ADD CONSTRAINT fk_exit_prior FOREIGN KEY(tenant_id,book_id,employment_id,prior_id)
  REFERENCES hcm_per_exit_current(tenant_id,book_id,employment_id,id);
END $scope$;
-- 报到查验必须按同源修订匹配原执行和改期执行。
DO $checks$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_arrival_check'::regclass AND conname='fk_try_case') THEN RETURN; END IF;
 ALTER TABLE hcm_execution ADD CONSTRAINT ux_exec7_revision UNIQUE(tenant_id,book_id,revision_id,id);
 ALTER TABLE hcm_per_arrival ADD CONSTRAINT ux_arrival7_root UNIQUE(tenant_id,book_id,case_id,id);
 ALTER TABLE hcm_per_arrival_check
  ADD CONSTRAINT fk_try_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_try_case FOREIGN KEY(tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_try_arrival FOREIGN KEY(tenant_id,book_id,case_id,arrival_id) REFERENCES hcm_per_arrival(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_try_inspection FOREIGN KEY(tenant_id,book_id,case_id,inspection_id) REFERENCES hcm_per_arrival(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_try_original FOREIGN KEY(tenant_id,book_id,revision_id,entry_exec_id) REFERENCES hcm_execution(tenant_id,book_id,revision_id,id),
  ADD CONSTRAINT fk_try_change FOREIGN KEY(tenant_id,book_id,change_revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_try_amend FOREIGN KEY(tenant_id,book_id,change_revision_id,change_exec_id) REFERENCES hcm_execution(tenant_id,book_id,revision_id,id),
  ADD CONSTRAINT fk_try_command FOREIGN KEY(tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id),
  ADD CONSTRAINT ck_try_exec CHECK(edition>0 AND entry_exec_id IS DISTINCT FROM change_exec_id
    AND (change_exec_id IS NULL OR change_revision_id IS NOT NULL));
 CREATE TRIGGER per_try_history BEFORE UPDATE OR DELETE ON hcm_per_arrival_check FOR EACH ROW EXECUTE FUNCTION per_material_history();
 -- 执行处置必须带当时代次，复核身份不取自后来的当前账号。
 ALTER TABLE hcm_per_decision
  ADD CONSTRAINT fk_decision_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_decision_revision FOREIGN KEY(tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_decision_execution FOREIGN KEY(tenant_id,book_id,revision_id,execution_id) REFERENCES hcm_execution(tenant_id,book_id,revision_id,id),
  ADD CONSTRAINT fk_decision_generation FOREIGN KEY(tenant_id,book_id,execution_id,instruction_generation)
   REFERENCES hcm_per_instruction(tenant_id,book_id,execution_id,generation),
  ADD CONSTRAINT fk_decision_block FOREIGN KEY(tenant_id,book_id,block_id) REFERENCES hcm_per_evidence(tenant_id,book_id,id),
  ADD CONSTRAINT fk_decision_reason FOREIGN KEY(tenant_id,reason_ref) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_decision_member FOREIGN KEY(tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_decision_binding FOREIGN KEY(binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_decision_command FOREIGN KEY(tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT fk_decision_checker FOREIGN KEY(tenant_id,check_member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_decision_checker_binding FOREIGN KEY(check_binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_decision_checker_command FOREIGN KEY(tenant_id,check_command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT ck_decision_execution CHECK(num_nonnulls(execution_id,execution_version,instruction_generation) IN (0,3)
    AND (kind<>'TERMINATE' OR block_id IS NOT NULL)),
  ADD CONSTRAINT ck_decision_roles CHECK(
    (num_nonnulls(check_member_id,check_binding_id,check_actor_key,check_principal_key,check_command_id)=0
      AND NOT(kind='CANCEL' AND state='COMPLETED'))
    OR (kind='CANCEL' AND num_nonnulls(check_member_id,check_binding_id,check_actor_key,check_command_id)=4
      AND check_binding_id<>binding_id AND check_member_id<>member_id AND check_command_id<>command_id
      AND NOT ARRAY[actor_key,principal_key] && ARRAY[check_actor_key,check_principal_key]));
 CREATE TRIGGER per_decision_actor BEFORE INSERT OR UPDATE ON hcm_per_decision FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 CREATE TRIGGER per_decision_check BEFORE INSERT OR UPDATE ON hcm_per_decision FOR EACH ROW EXECUTE FUNCTION per_check_actor('check_member_id','check_binding_id');
END $checks$;
