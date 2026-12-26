-- 仅用于合成模式的兼容约束试装，不接入旧版启动路径。
DO $materials$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_profile'::regclass AND conname='ex_per_profile_active' AND convalidated) THEN
  RETURN;
 END IF;
 ALTER TABLE hcm_per_profile
  ADD CONSTRAINT ck_per_profile_interval CHECK (active_until IS NULL OR active_from<active_until),
  ADD CONSTRAINT ex_per_profile_active EXCLUDE USING gist
   (tenant_id WITH =,person_id WITH =,field_code WITH =,tstzrange(active_from,active_until,'[)') WITH &&);
 ALTER TABLE hcm_per_secret
  ADD CONSTRAINT ck_per_secret_source CHECK (num_nonnulls(case_id,batch_id,command_id,person_id)>0),
  ADD CONSTRAINT ck_per_secret_storage CHECK (
    (erase_state='PURGED' AND purged_at IS NOT NULL AND cipher IS NULL AND object_key IS NULL)
    OR (erase_state IN ('OPEN','SEALED','DELETING') AND purged_at IS NULL AND num_nonnulls(cipher,object_key)=1)),
  ADD CONSTRAINT ck_per_secret_version CHECK (key_version>0 AND erase_epoch>=0);
 -- 同源链的外键必须能同时核对原批、原组、原行。业务账套另核。
 ALTER TABLE hcm_per_group ADD CONSTRAINT ux_per_group_import UNIQUE(tenant_id,book_id,batch_id,id);
 ALTER TABLE hcm_per_item ADD CONSTRAINT ux_per_item_import UNIQUE(tenant_id,book_id,group_id,id,row_no);
 ALTER TABLE hcm_per_import_line
  ADD CONSTRAINT fk_per_line_tenant FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_line_group FOREIGN KEY (tenant_id,source_book_id,batch_id,group_id) REFERENCES hcm_per_group(tenant_id,book_id,batch_id,id),
  ADD CONSTRAINT fk_per_line_item FOREIGN KEY (tenant_id,source_book_id,group_id,item_id,row_no) REFERENCES hcm_per_item(tenant_id,book_id,group_id,id,row_no),
  ADD CONSTRAINT fk_per_line_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_line_previous FOREIGN KEY (tenant_id,prior_id) REFERENCES hcm_per_import_line(tenant_id,id),
  ADD CONSTRAINT fk_per_line_registration FOREIGN KEY (tenant_id,registration_id) REFERENCES hcm_per_registration(tenant_id,id),
  ADD CONSTRAINT fk_per_line_command FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_line_case FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_line_revision FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_line_pair FOREIGN KEY (tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_per_line_review FOREIGN KEY (tenant_id,book_id,review_id) REFERENCES hcm_per_review(tenant_id,book_id,id);
 -- 公司级空范围按零归并；门店必须正数且属于本企业。
 CREATE UNIQUE INDEX ux_per_policy_scope_version ON hcm_per_field_policy(tenant_id,company_key,coalesce(org_id,0),edition);
 CREATE UNIQUE INDEX ux_per_policy_scope_open ON hcm_per_field_policy(tenant_id,company_key,coalesce(org_id,0)) WHERE ended_at IS NULL;
 ALTER TABLE hcm_per_field_policy
  ADD CONSTRAINT fk_per_matrix_tenant FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_matrix_org FOREIGN KEY (tenant_id,org_id) REFERENCES sys_org_units(tenant_id,id),
  ADD CONSTRAINT fk_per_matrix_member FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_per_matrix_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_per_matrix_command FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT fk_per_matrix_reason FOREIGN KEY (tenant_id,reason_ref) REFERENCES hcm_per_secret(tenant_id,id);
 CREATE TRIGGER per_matrix_actor BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_field_policy
  FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 ALTER TABLE hcm_per_secret
  ADD CONSTRAINT fk_per_secret_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_secret_case_id FOREIGN KEY (tenant_id,case_id) REFERENCES hcm_case(tenant_id,id),
  ADD CONSTRAINT fk_per_secret_person_id FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id),
  ADD CONSTRAINT fk_per_secret_batch_id FOREIGN KEY (tenant_id,batch_id) REFERENCES hcm_per_batch(tenant_id,id),
  ADD CONSTRAINT fk_per_secret_command_id FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id);
 ALTER TABLE hcm_per_profile
  ADD CONSTRAINT fk_per_profile_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_profile_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_per_profile_person_id FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id),
  ADD CONSTRAINT fk_per_profile_revision_id FOREIGN KEY (tenant_id,revision_id) REFERENCES hcm_revision(tenant_id,id),
  ADD CONSTRAINT fk_per_profile_command_id FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT ux_per_profile_secret UNIQUE(tenant_id,id,secret_id);
 ALTER TABLE hcm_per_retention
  ADD CONSTRAINT fk_per_retention_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_retention_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_per_retention_book_id FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_retention_case_id FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_retention_employment_id FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
  ADD CONSTRAINT fk_per_retention_profile_id_secret_id FOREIGN KEY (tenant_id,profile_id,secret_id) REFERENCES hcm_per_profile(tenant_id,id,secret_id);
 ALTER TABLE hcm_per_note
  ADD CONSTRAINT fk_per_note_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_note_member_id FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_per_note_binding_id FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_per_note_employment_id FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
  ADD CONSTRAINT fk_per_note_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_per_note_command_id FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT ck_per_note_clear CHECK (cleared=(secret_id IS NULL));
 CREATE TRIGGER per_note_actor BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_note
  FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 -- 未建档时原单密文可以不含正式人员；已有明确主体的密文禁止与他人资料拼接。
 CREATE FUNCTION per_profile_owner() RETURNS trigger LANGUAGE plpgsql AS $$
 DECLARE
  key_id bigint;
  owner_id bigint;
 BEGIN
  IF TG_TABLE_NAME='hcm_per_secret' THEN
   -- 若已无任何来源，仍由来源检查按原有原因拒绝。
   IF num_nonnulls(NEW.case_id,NEW.batch_id,NEW.command_id,NEW.person_id)=0 THEN RETURN NEW; END IF;
   IF OLD.person_id IS NOT NULL AND NEW.person_id IS DISTINCT FROM OLD.person_id THEN
    RAISE EXCEPTION 'PER_SECRET_OWNER' USING ERRCODE='23503';
   END IF;
   key_id:=NEW.id;
  ELSE
   IF NEW.secret_id IS NULL OR NEW.person_id IS NULL THEN RETURN NEW; END IF;
   key_id:=NEW.secret_id;
   -- 先串行锁定同一资料，不能让两个异主引用同时通过空归属检查。
   SELECT person_id INTO owner_id FROM hcm_per_secret
    WHERE tenant_id=NEW.tenant_id AND id=key_id FOR NO KEY UPDATE;
   IF owner_id IS NOT NULL AND owner_id<>NEW.person_id THEN
    RAISE EXCEPTION 'PER_PROFILE_OWNER' USING ERRCODE='23503';
   END IF;
  END IF;
  IF NEW.person_id IS NOT NULL AND (EXISTS(
   SELECT FROM hcm_per_profile p WHERE p.tenant_id=NEW.tenant_id AND p.secret_id=key_id AND p.person_id<>NEW.person_id)
   OR EXISTS(SELECT FROM hcm_per_view_log v WHERE v.tenant_id=NEW.tenant_id AND v.secret_id=key_id AND v.person_id<>NEW.person_id)) THEN
   RAISE EXCEPTION 'PER_MATERIAL_OWNER' USING ERRCODE='23503';
  END IF;
  RETURN NEW;
 END $$;
 CREATE TRIGGER per_view_owner BEFORE INSERT ON hcm_per_view_log FOR EACH ROW EXECUTE FUNCTION per_profile_owner();
 CREATE TRIGGER per_profile_owner BEFORE INSERT OR UPDATE OF tenant_id,secret_id,person_id ON hcm_per_profile
  FOR EACH ROW EXECUTE FUNCTION per_profile_owner();
 CREATE TRIGGER per_profile_owner BEFORE UPDATE OF person_id ON hcm_per_secret
  FOR EACH ROW EXECUTE FUNCTION per_profile_owner();
 ALTER TABLE hcm_per_asset
  ADD CONSTRAINT fk_per_asset_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_asset_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_per_asset_file_ref_id FOREIGN KEY (tenant_id,file_ref_id) REFERENCES hcm_file_ref(tenant_id,id),
  ADD CONSTRAINT fk_per_asset_artifact_id FOREIGN KEY (tenant_id,artifact_id) REFERENCES hcm_per_artifact(tenant_id,id);
 ALTER TABLE hcm_per_recognition
  ADD CONSTRAINT fk_per_recognition_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_recognition_asset_id FOREIGN KEY (tenant_id,asset_id) REFERENCES hcm_per_asset(tenant_id,id),
  ADD CONSTRAINT fk_per_recognition_result_secret_id FOREIGN KEY (tenant_id,result_secret_id) REFERENCES hcm_per_secret(tenant_id,id);
 ALTER TABLE hcm_per_view_log
  ADD CONSTRAINT fk_per_view_log_book_id FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_view_log_user_id FOREIGN KEY (tenant_id,user_id) REFERENCES sys_users(tenant_id,id),
  ADD CONSTRAINT fk_per_view_log_binding_id_user_id FOREIGN KEY (binding_id,user_id) REFERENCES hcm_person_binding(id,user_id),
  ADD CONSTRAINT fk_per_view_log_case_id FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_view_log_person_id FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id),
  ADD CONSTRAINT fk_per_view_log_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT fk_per_view_log_revision_id FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_view_log_case_id_revision_id FOREIGN KEY (tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id),
  ADD CONSTRAINT fk_per_view_log_task_id FOREIGN KEY (tenant_id,book_id,task_id) REFERENCES hcm_task(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_view_log_pool_id FOREIGN KEY (tenant_id,book_id,pool_id) REFERENCES hcm_per_task_pool(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_view_log_review_id FOREIGN KEY (tenant_id,book_id,review_id) REFERENCES hcm_per_review(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_view_log_asset_id FOREIGN KEY (tenant_id,asset_id) REFERENCES hcm_per_asset(tenant_id,id);
 ALTER TABLE hcm_per_stewardship
  ADD CONSTRAINT fk_per_stewardship_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_stewardship_member_id FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_per_stewardship_binding_id FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_per_stewardship_start_command_id FOREIGN KEY (tenant_id,start_command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT fk_per_stewardship_end_command_id FOREIGN KEY (tenant_id,end_command_id) REFERENCES hcm_command(tenant_id,id);
 CREATE TRIGGER per_stewardship_actor BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_stewardship
  FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 ALTER TABLE hcm_per_upload
  ADD CONSTRAINT fk_per_upload_book_id FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_upload_member_id FOREIGN KEY (tenant_id,member_id) REFERENCES sys_memberships(tenant_id,id),
  ADD CONSTRAINT fk_per_upload_binding_id FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_per_upload_command_id FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_upload_root_id FOREIGN KEY (tenant_id,book_id,root_id) REFERENCES hcm_per_upload(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_upload_batch_id FOREIGN KEY (tenant_id,book_id,batch_id) REFERENCES hcm_per_batch(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_upload_asset_id FOREIGN KEY (tenant_id,asset_id) REFERENCES hcm_per_asset(tenant_id,id);
 CREATE TRIGGER per_upload_actor BEFORE INSERT OR UPDATE OF tenant_id,member_id,binding_id ON hcm_per_upload
  FOR EACH ROW EXECUTE FUNCTION per_check_actor('member_id','binding_id');
 ALTER TABLE hcm_per_part
  ADD CONSTRAINT fk_per_part_book_id FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_part_upload_id FOREIGN KEY (tenant_id,book_id,upload_id) REFERENCES hcm_per_upload(tenant_id,book_id,id);
 ALTER TABLE hcm_per_hold
  ADD CONSTRAINT fk_per_hold_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_hold_prior_id FOREIGN KEY (tenant_id,prior_id) REFERENCES hcm_per_hold(tenant_id,id),
  ADD CONSTRAINT fk_per_hold_retention_id FOREIGN KEY (tenant_id,retention_id) REFERENCES hcm_per_retention(tenant_id,id);
 ALTER TABLE hcm_per_archive_map
  ADD CONSTRAINT fk_per_archive_map_tenant_id FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_archive_map_command_id FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id),
  ADD CONSTRAINT fk_per_archive_map_secret_id FOREIGN KEY (tenant_id,secret_id) REFERENCES hcm_per_secret(tenant_id,id);
 -- 查阅按件追加。经办、审批、同名复核保留各自实证，历史不可改写。
 ALTER TABLE hcm_per_asset ADD CONSTRAINT ux_per_asset_secret_link UNIQUE(tenant_id,id,secret_id);
 ALTER TABLE hcm_per_task_pool
  ADD CONSTRAINT ux_per_pool_task_link UNIQUE(tenant_id,book_id,id,task_id,binding_id),
  ADD CONSTRAINT ux_per_pool_review_link UNIQUE(tenant_id,book_id,id,review_id,generation,binding_id);
 ALTER TABLE hcm_per_view_log
  ADD CONSTRAINT fk_per_view_document FOREIGN KEY (tenant_id,asset_id,secret_id) REFERENCES hcm_per_asset(tenant_id,id,secret_id),
  ADD CONSTRAINT fk_per_view_task_pool FOREIGN KEY (tenant_id,book_id,pool_id,task_id,binding_id)
   REFERENCES hcm_per_task_pool(tenant_id,book_id,id,task_id,binding_id),
  ADD CONSTRAINT fk_per_view_review_pool FOREIGN KEY (tenant_id,book_id,pool_id,review_id,generation,binding_id)
   REFERENCES hcm_per_task_pool(tenant_id,book_id,id,review_id,generation,binding_id),
  ADD CONSTRAINT ck_per_view_context CHECK (
   (purpose<>'OWNER' OR (owner_epoch IS NOT NULL AND owner_epoch>0)) AND
   (purpose<>'APPROVAL' OR (task_id IS NOT NULL AND pool_id IS NOT NULL AND review_id IS NULL)) AND
   (purpose<>'NAME' OR (task_id IS NULL AND review_id IS NOT NULL AND pool_id IS NOT NULL AND
    generation IS NOT NULL AND generation>0 AND set_digest IS NOT NULL)));
 CREATE FUNCTION per_material_history() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  RAISE EXCEPTION 'PER_MATERIAL_HISTORY' USING ERRCODE='23514';
 END $$;
 CREATE TRIGGER per_view_history BEFORE UPDATE OR DELETE ON hcm_per_view_log FOR EACH ROW EXECUTE FUNCTION per_material_history();
 CREATE TRIGGER per_note_history BEFORE UPDATE OR DELETE ON hcm_per_note FOR EACH ROW EXECUTE FUNCTION per_material_history();
END
$materials$;
