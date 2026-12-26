-- 从随包 0007～0010 与四组引用脚本逐项列出人事外键，不执行目录中的动态 SQL。
-- 外键启用并不证明恢复时逐行执行过。按 MATCH SIMPLE 跳过任一空列，在安装锁内一次核对。
DO $references$
DECLARE missing text;
BEGIN
 SELECT CASE
  -- hcm_per_access_link
  WHEN EXISTS (SELECT FROM hcm_per_access_link r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_per_access_command'
  WHEN EXISTS (SELECT FROM hcm_per_access_link r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_access_employment'
  WHEN EXISTS (SELECT FROM hcm_per_access_link r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_access_link_book'
  -- hcm_per_activation
  WHEN EXISTS (SELECT FROM hcm_per_activation r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_act_command'
  WHEN EXISTS (SELECT FROM hcm_per_activation r WHERE (r.tenant_id,r.credential_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_user_credentials p WHERE (p.tenant_id,p.id,p.user_id)=(r.tenant_id,r.credential_id,r.user_id))) THEN 'fk_per_act_cred'
  WHEN EXISTS (SELECT FROM hcm_per_activation r WHERE (r.tenant_id,r.operator_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_users p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.operator_id))) THEN 'fk_per_act_operator'
  WHEN EXISTS (SELECT FROM hcm_per_activation r WHERE (r.tenant_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_users p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.user_id))) THEN 'fk_per_act_user'
  -- hcm_per_archive_map
  WHEN EXISTS (SELECT FROM hcm_per_archive_map r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_archive_map_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_archive_map r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_archive_map_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_archive_map r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_archive_map_tenant_id'
  -- hcm_per_arrival
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_arrival_binding'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_arrival_book'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_arrival_case'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_arrival_command'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.book_id,r.lock_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_period_lock p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.lock_id))) THEN 'fk_arrival_lock'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_arrival_member'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.book_id,r.case_id,r.episode_key,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_arrival p WHERE (p.tenant_id,p.book_id,p.case_id,p.episode_key,p.id)=(r.tenant_id,r.book_id,r.case_id,r.episode_key,r.prior_id))) THEN 'fk_arrival_prior'
  WHEN EXISTS (SELECT FROM hcm_per_arrival r WHERE (r.tenant_id,r.reason_ref) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.reason_ref))) THEN 'fk_arrival_reason'
  -- hcm_per_arrival_check
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.change_revision_id,r.change_exec_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.revision_id,p.id)=(r.tenant_id,r.book_id,r.change_revision_id,r.change_exec_id))) THEN 'fk_try_amend'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.case_id,r.arrival_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_arrival p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.arrival_id))) THEN 'fk_try_arrival'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_try_book'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_try_case'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.change_revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.change_revision_id))) THEN 'fk_try_change'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_try_command'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.case_id,r.inspection_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_arrival p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.inspection_id))) THEN 'fk_try_inspection'
  WHEN EXISTS (SELECT FROM hcm_per_arrival_check r WHERE (r.tenant_id,r.book_id,r.revision_id,r.entry_exec_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.revision_id,p.id)=(r.tenant_id,r.book_id,r.revision_id,r.entry_exec_id))) THEN 'fk_try_original'
  -- hcm_per_artifact
  WHEN EXISTS (SELECT FROM hcm_per_artifact r WHERE (r.tenant_id,r.book_id,r.batch_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_batch p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.batch_id))) THEN 'fk_per_artifact_batch'
  WHEN EXISTS (SELECT FROM hcm_per_artifact r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_artifact_scope'
  -- hcm_per_asset
  WHEN EXISTS (SELECT FROM hcm_per_asset r WHERE (r.tenant_id,r.artifact_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_artifact p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.artifact_id))) THEN 'fk_per_asset_artifact_id'
  WHEN EXISTS (SELECT FROM hcm_per_asset r WHERE (r.tenant_id,r.file_ref_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_file_ref p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.file_ref_id))) THEN 'fk_per_asset_file_ref_id'
  WHEN EXISTS (SELECT FROM hcm_per_asset r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_asset_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_asset r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_asset_tenant_id'
  -- hcm_per_basis
  WHEN EXISTS (SELECT FROM hcm_per_basis r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_basis_revision'
  WHEN EXISTS (SELECT FROM hcm_per_basis r WHERE (r.tenant_id,r.segment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_segment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.segment_id))) THEN 'fk_per_basis_segment'
  -- hcm_per_batch
  WHEN EXISTS (SELECT FROM hcm_per_batch r WHERE (r.binding_id,r.owner_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id,p.user_id)=(r.binding_id,r.owner_id))) THEN 'fk_per_batch_binding'
  WHEN EXISTS (SELECT FROM hcm_per_batch r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_per_batch_command'
  WHEN EXISTS (SELECT FROM hcm_per_batch r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_batch_scope'
  -- hcm_per_capacity
  WHEN EXISTS (SELECT FROM hcm_per_capacity r WHERE (r.tenant_id,r.superseded_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.superseded_by))) THEN 'fk_per_capacity_next'
  WHEN EXISTS (SELECT FROM hcm_per_capacity r WHERE (r.tenant_id,r.org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.org_id))) THEN 'fk_per_capacity_org'
  WHEN EXISTS (SELECT FROM hcm_per_capacity r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_capacity_policy'
  WHEN EXISTS (SELECT FROM hcm_per_capacity r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_capacity_tenant'
  -- hcm_per_change
  WHEN EXISTS (SELECT FROM hcm_per_change r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_change_book'
  WHEN EXISTS (SELECT FROM hcm_per_change r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_per_change_command'
  WHEN EXISTS (SELECT FROM hcm_per_change r WHERE (r.tenant_id,r.event_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_event p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.event_id))) THEN 'fk_per_change_event'
  WHEN EXISTS (SELECT FROM hcm_per_change r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_change_revision'
  -- hcm_per_claim
  WHEN EXISTS (SELECT FROM hcm_per_claim r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_claim_book'
  WHEN EXISTS (SELECT FROM hcm_per_claim r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_claim_revision'
  -- hcm_per_counter
  WHEN EXISTS (SELECT FROM hcm_per_counter r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_counter_policy'
  -- hcm_per_decision
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_decision_binding'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.book_id,r.block_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_evidence p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.block_id))) THEN 'fk_decision_block'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_decision_book'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.check_member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.check_member_id))) THEN 'fk_decision_checker'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.check_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.check_binding_id))) THEN 'fk_decision_checker_binding'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.check_command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.check_command_id))) THEN 'fk_decision_checker_command'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_decision_command'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.book_id,r.revision_id,r.execution_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.revision_id,p.id)=(r.tenant_id,r.book_id,r.revision_id,r.execution_id))) THEN 'fk_decision_execution'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.book_id,r.execution_id,r.instruction_generation) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_instruction p WHERE (p.tenant_id,p.book_id,p.execution_id,p.generation)=(r.tenant_id,r.book_id,r.execution_id,r.instruction_generation))) THEN 'fk_decision_generation'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_decision_member'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.reason_ref) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.reason_ref))) THEN 'fk_decision_reason'
  WHEN EXISTS (SELECT FROM hcm_per_decision r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_decision_revision'
  -- hcm_per_delivery
  WHEN EXISTS (SELECT FROM hcm_per_delivery r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_delivery_book'
  WHEN EXISTS (SELECT FROM hcm_per_delivery r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_delivery_command'
  WHEN EXISTS (SELECT FROM hcm_per_delivery r WHERE (r.tenant_id,r.book_id,r.followup_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_followup p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.followup_id))) THEN 'fk_delivery_followup'
  WHEN EXISTS (SELECT FROM hcm_per_delivery r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_delivery_revision'
  -- hcm_per_docket
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.owner_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.owner_binding_id))) THEN 'fk_per_docket_binding'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_docket_book'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_per_docket_case'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.org_id))) THEN 'fk_per_docket_org'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.other_org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.other_org_id))) THEN 'fk_per_docket_other'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.owner_member) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.owner_member))) THEN 'fk_per_docket_owner'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.book_id,r.parent_revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.parent_revision_id))) THEN 'fk_per_docket_parent'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_docket_person'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.book_id,r.root_case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.root_case_id))) THEN 'fk_per_docket_root'
  WHEN EXISTS (SELECT FROM hcm_per_docket r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_docket_work'
  -- hcm_per_effect
  WHEN EXISTS (SELECT FROM hcm_per_effect r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_effect_book'
  WHEN EXISTS (SELECT FROM hcm_per_effect r WHERE (r.tenant_id,r.book_id,r.execution_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.execution_id))) THEN 'fk_per_effect_execution'
  WHEN EXISTS (SELECT FROM hcm_per_effect r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_effect_revision'
  -- hcm_per_employment
  WHEN EXISTS (SELECT FROM hcm_per_employment r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_employment_person'
  WHEN EXISTS (SELECT FROM hcm_per_employment r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_employment_revision'
  -- hcm_per_entry_access
  WHEN EXISTS (SELECT FROM hcm_per_entry_access r WHERE (r.binding_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id,p.user_id)=(r.binding_id,r.user_id))) THEN 'fk_per_entry_binding'
  WHEN EXISTS (SELECT FROM hcm_per_entry_access r WHERE (r.tenant_id,r.book_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.case_id))) THEN 'fk_per_entry_case'
  WHEN EXISTS (SELECT FROM hcm_per_entry_access r WHERE (r.tenant_id,r.member_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id,p.user_id)=(r.tenant_id,r.member_id,r.user_id))) THEN 'fk_per_entry_member'
  WHEN EXISTS (SELECT FROM hcm_per_entry_access r WHERE (r.tenant_id,r.case_id,r.registration_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_registration p WHERE (p.tenant_id,p.case_id,p.id)=(r.tenant_id,r.case_id,r.registration_id))) THEN 'fk_per_entry_reg'
  WHEN EXISTS (SELECT FROM hcm_per_entry_access r WHERE (r.tenant_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_users p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.user_id))) THEN 'fk_per_entry_user'
  -- hcm_per_evidence
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.tenant_id,r.book_id,r.followup_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_followup p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.followup_id))) THEN 'fk_evidence_followup'
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_proof_binding'
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_proof_command'
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_proof_member'
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.tenant_id,r.book_id,r.reply_to) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_evidence p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.reply_to))) THEN 'fk_per_proof_reply'
  WHEN EXISTS (SELECT FROM hcm_per_evidence r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_proof_revision'
  -- hcm_per_exclusion
  WHEN EXISTS (SELECT FROM hcm_per_exclusion r WHERE (r.tenant_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.case_id,p.id)=(r.tenant_id,r.case_id,r.revision_id))) THEN 'fk_per_exclusion_revision'
  WHEN EXISTS (SELECT FROM hcm_per_exclusion r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_exclusion_tenant'
  -- hcm_per_exit_current
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.tenant_id,r.book_id,r.approval_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.approval_id))) THEN 'fk_exit_approval'
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_exit_book'
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_exit_job'
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.tenant_id,r.book_id,r.employment_id,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_exit_current p WHERE (p.tenant_id,p.book_id,p.employment_id,p.id)=(r.tenant_id,r.book_id,r.employment_id,r.prior_id))) THEN 'fk_exit_prior'
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_exit_revision'
  WHEN EXISTS (SELECT FROM hcm_per_exit_current r WHERE (r.submit_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.submit_binding_id))) THEN 'fk_exit_submit'
  -- hcm_per_field_policy
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_matrix_binding'
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_matrix_command'
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_matrix_member'
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.tenant_id,r.org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.org_id))) THEN 'fk_per_matrix_org'
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.tenant_id,r.reason_ref) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.reason_ref))) THEN 'fk_per_matrix_reason'
  WHEN EXISTS (SELECT FROM hcm_per_field_policy r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_matrix_tenant'
  -- hcm_per_followup
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.book_id,r.case_id,r.episode_key,r.arrival_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_arrival p WHERE (p.tenant_id,p.book_id,p.case_id,p.episode_key,p.id)=(r.tenant_id,r.book_id,r.case_id,r.episode_key,r.arrival_id))) THEN 'fk_followup_arrival'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_followup_book'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_followup_case'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.book_id,r.handoff_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_handoff p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.handoff_id))) THEN 'fk_followup_handoff'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.owner_member) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.owner_member))) THEN 'fk_followup_owner'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_followup p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.prior_id))) THEN 'fk_followup_prior'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.reason_ref) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.reason_ref))) THEN 'fk_followup_reason'
  WHEN EXISTS (SELECT FROM hcm_per_followup r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_followup_work'
  -- hcm_per_grant_basis
  WHEN EXISTS (SELECT FROM hcm_per_grant_basis r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_basis7_binding'
  WHEN EXISTS (SELECT FROM hcm_per_grant_basis r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_basis7_book'
  WHEN EXISTS (SELECT FROM hcm_per_grant_basis r WHERE (r.tenant_id,r.book_id,r.grant_row_id,r.access_link_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_access_link p WHERE (p.tenant_id,p.book_id,p.grant_row_id,p.id)=(r.tenant_id,r.book_id,r.grant_row_id,r.access_link_id))) THEN 'fk_basis7_link'
  -- hcm_per_group
  WHEN EXISTS (SELECT FROM hcm_per_group r WHERE (r.tenant_id,r.book_id,r.batch_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_batch p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.batch_id))) THEN 'fk_per_group_batch'
  WHEN EXISTS (SELECT FROM hcm_per_group r WHERE (r.tenant_id,r.book_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.case_id))) THEN 'fk_per_group_case'
  WHEN EXISTS (SELECT FROM hcm_per_group r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_per_group_revision'
  WHEN EXISTS (SELECT FROM hcm_per_group r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_group_scope'
  -- hcm_per_handoff
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.book_id,r.followup_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_followup p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.followup_id))) THEN 'fk_handoff_item'
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.book_id,r.paid_basis_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_handoff p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.paid_basis_id))) THEN 'fk_handoff_paid'
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_handoff_book'
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_handoff_job'
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.book_id,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_handoff p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.prior_id))) THEN 'fk_per_handoff_prior'
  WHEN EXISTS (SELECT FROM hcm_per_handoff r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_handoff_revision'
  -- hcm_per_hold
  WHEN EXISTS (SELECT FROM hcm_per_hold r WHERE (r.tenant_id,r.followup_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_followup p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.followup_id))) THEN 'fk_hold_followup'
  WHEN EXISTS (SELECT FROM hcm_per_hold r WHERE (r.tenant_id,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_hold p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.prior_id))) THEN 'fk_per_hold_prior_id'
  WHEN EXISTS (SELECT FROM hcm_per_hold r WHERE (r.tenant_id,r.retention_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_retention p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.retention_id))) THEN 'fk_per_hold_retention_id'
  WHEN EXISTS (SELECT FROM hcm_per_hold r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_hold_tenant_id'
  -- hcm_per_identifier
  WHEN EXISTS (SELECT FROM hcm_per_identifier r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_identifier_person'
  WHEN EXISTS (SELECT FROM hcm_per_identifier r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_identifier_revision'
  -- hcm_per_import_line
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_line_book'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.case_id))) THEN 'fk_per_line_case'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_per_line_command'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.source_book_id,r.batch_id,r.group_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_group p WHERE (p.tenant_id,p.book_id,p.batch_id,p.id)=(r.tenant_id,r.source_book_id,r.batch_id,r.group_id))) THEN 'fk_per_line_group'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.source_book_id,r.group_id,r.item_id,r.row_no) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_item p WHERE (p.tenant_id,p.book_id,p.group_id,p.id,p.row_no)=(r.tenant_id,r.source_book_id,r.group_id,r.item_id,r.row_no))) THEN 'fk_per_line_item'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_per_line_pair'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.prior_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_import_line p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.prior_id))) THEN 'fk_per_line_previous'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.registration_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_registration p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.registration_id))) THEN 'fk_per_line_registration'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id,r.review_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_review p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.review_id))) THEN 'fk_per_line_review'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_line_revision'
  WHEN EXISTS (SELECT FROM hcm_per_import_line r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_line_tenant'
  -- hcm_per_instruction
  WHEN EXISTS (SELECT FROM hcm_per_instruction r WHERE (r.tenant_id,r.book_id,r.amend_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.amend_id))) THEN 'fk_instruction_amend'
  WHEN EXISTS (SELECT FROM hcm_per_instruction r WHERE (r.tenant_id,r.book_id,r.current_block_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_evidence p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.current_block_id))) THEN 'fk_instruction_block'
  WHEN EXISTS (SELECT FROM hcm_per_instruction r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_instruction_book'
  WHEN EXISTS (SELECT FROM hcm_per_instruction r WHERE (r.tenant_id,r.book_id,r.inspection_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_arrival p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.inspection_id))) THEN 'fk_instruction_check'
  WHEN EXISTS (SELECT FROM hcm_per_instruction r WHERE (r.tenant_id,r.book_id,r.execution_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_execution p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.execution_id))) THEN 'fk_instruction_exec'
  -- hcm_per_involvement
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_involve_binding'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_per_involve_case'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_involve_command'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_involve_member'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.role_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.role_binding_id))) THEN 'fk_per_involve_role'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.tenant_id,r.role_member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.role_member_id))) THEN 'fk_per_involve_role_member'
  WHEN EXISTS (SELECT FROM hcm_per_involvement r WHERE (r.tenant_id,r.book_id,r.root_case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.root_case_id))) THEN 'fk_per_involve_root'
  -- hcm_per_item
  WHEN EXISTS (SELECT FROM hcm_per_item r WHERE (r.tenant_id,r.book_id,r.group_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_group p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.group_id))) THEN 'fk_per_item_group'
  WHEN EXISTS (SELECT FROM hcm_per_item r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_item_scope'
  -- hcm_per_note
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_note_binding_id'
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_note_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_note_employment_id'
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_note_member_id'
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_note_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_note r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_note_tenant_id'
  -- hcm_per_number_hold
  WHEN EXISTS (SELECT FROM hcm_per_number_hold r WHERE (r.tenant_id,r.owner_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_staff_owner p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.owner_id))) THEN 'fk_per_number_owner'
  WHEN EXISTS (SELECT FROM hcm_per_number_hold r WHERE (r.tenant_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.case_id,p.id)=(r.tenant_id,r.case_id,r.revision_id))) THEN 'fk_per_number_revision'
  WHEN EXISTS (SELECT FROM hcm_per_number_hold r WHERE (r.tenant_id,r.series_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_series p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.series_id))) THEN 'fk_per_number_series'
  -- hcm_per_part
  WHEN EXISTS (SELECT FROM hcm_per_part r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_part_book_id'
  WHEN EXISTS (SELECT FROM hcm_per_part r WHERE (r.tenant_id,r.book_id,r.upload_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_upload p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.upload_id))) THEN 'fk_per_part_upload_id'
  -- hcm_per_pay
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id,r.amount_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.amount_id))) THEN 'fk_per_pay_amount'
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id,r.replaced_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.replaced_by))) THEN 'fk_per_pay_next'
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_pay_policy'
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_pay_revision'
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_pay_tenant'
  WHEN EXISTS (SELECT FROM hcm_per_pay r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_pay_work'
  -- hcm_per_period_lock
  WHEN EXISTS (SELECT FROM hcm_per_period_lock r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_lock_book'
  WHEN EXISTS (SELECT FROM hcm_per_period_lock r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_lock_policy'
  -- hcm_per_person
  WHEN EXISTS (SELECT FROM hcm_per_person r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_person_origin'
  WHEN EXISTS (SELECT FROM hcm_per_person r WHERE (r.tenant_id,r.canonical_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.canonical_id))) THEN 'fk_per_person_root'
  WHEN EXISTS (SELECT FROM hcm_per_person r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_person_tenant'
  -- hcm_per_policy
  WHEN EXISTS (SELECT FROM hcm_per_policy r WHERE (r.checker_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.checker_binding_id))) THEN 'fk_per_policy_checker'
  WHEN EXISTS (SELECT FROM hcm_per_policy r WHERE (r.tenant_id,r.closed_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.closed_by))) THEN 'fk_per_policy_closed'
  WHEN EXISTS (SELECT FROM hcm_per_policy r WHERE (r.maker_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.maker_binding_id))) THEN 'fk_per_policy_maker'
  WHEN EXISTS (SELECT FROM hcm_per_policy r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_policy_tenant'
  -- hcm_per_post_version
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_post_book'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.department_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.department_id))) THEN 'fk_per_post_department'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.replaced_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.replaced_by))) THEN 'fk_per_post_next'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.org_id))) THEN 'fk_per_post_org'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_post_policy'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.position_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_positions p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.position_id))) THEN 'fk_per_post_position'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_post_tenant'
  WHEN EXISTS (SELECT FROM hcm_per_post_version r WHERE (r.tenant_id,r.org_id,r.org_version_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_org_version p WHERE (p.tenant_id,p.org_id,p.id)=(r.tenant_id,r.org_id,r.org_version_id))) THEN 'fk_per_post_version'
  -- hcm_per_profile
  WHEN EXISTS (SELECT FROM hcm_per_profile r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_profile_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_profile r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_profile_person_id'
  WHEN EXISTS (SELECT FROM hcm_per_profile r WHERE (r.tenant_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.revision_id))) THEN 'fk_per_profile_revision_id'
  WHEN EXISTS (SELECT FROM hcm_per_profile r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_profile_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_profile r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_profile_tenant_id'
  -- hcm_per_recognition
  WHEN EXISTS (SELECT FROM hcm_per_recognition r WHERE (r.tenant_id,r.asset_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_asset p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.asset_id))) THEN 'fk_per_recognition_asset_id'
  WHEN EXISTS (SELECT FROM hcm_per_recognition r WHERE (r.tenant_id,r.result_secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.result_secret_id))) THEN 'fk_per_recognition_result_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_recognition r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_recognition_tenant_id'
  -- hcm_per_registration
  WHEN EXISTS (SELECT FROM hcm_per_registration r WHERE (r.tenant_id,r.alias_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_registration p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.alias_id))) THEN 'fk_per_reg_alias'
  WHEN EXISTS (SELECT FROM hcm_per_registration r WHERE (r.tenant_id,r.issue_book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.issue_book_id))) THEN 'fk_per_reg_book'
  WHEN EXISTS (SELECT FROM hcm_per_registration r WHERE (r.tenant_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.case_id))) THEN 'fk_per_reg_case'
  WHEN EXISTS (SELECT FROM hcm_per_registration r WHERE (r.tenant_id,r.issuer_member) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.issuer_member))) THEN 'fk_per_reg_member'
  WHEN EXISTS (SELECT FROM hcm_per_registration r WHERE (r.tenant_id,r.template_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.template_id))) THEN 'fk_per_reg_policy'
  -- hcm_per_resolution
  WHEN EXISTS (SELECT FROM hcm_per_resolution r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_resolution_book'
  WHEN EXISTS (SELECT FROM hcm_per_resolution r WHERE (r.tenant_id,r.new_person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.new_person_id))) THEN 'fk_per_resolution_new'
  WHEN EXISTS (SELECT FROM hcm_per_resolution r WHERE (r.tenant_id,r.old_person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.old_person_id))) THEN 'fk_per_resolution_old'
  WHEN EXISTS (SELECT FROM hcm_per_resolution r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_resolution_revision'
  -- hcm_per_retention
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_retention_book_id'
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id,r.book_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.case_id))) THEN 'fk_per_retention_case_id'
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_retention_employment_id'
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id,r.profile_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_profile p WHERE (p.tenant_id,p.id,p.secret_id)=(r.tenant_id,r.profile_id,r.secret_id))) THEN 'fk_per_retention_profile_id_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_retention_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_retention r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_retention_tenant_id'
  -- hcm_per_review
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.check_binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.check_binding_id))) THEN 'fk_per_check_binding'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.check_command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.check_command_id))) THEN 'fk_per_check_command'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.check_member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.check_member_id))) THEN 'fk_per_check_member'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_review_binding'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.candidate_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.candidate_id))) THEN 'fk_per_review_candidate'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_review_command'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_review_member'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.book_id,r.proof_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_evidence p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.proof_id))) THEN 'fk_per_review_proof'
  WHEN EXISTS (SELECT FROM hcm_per_review r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_review_revision'
  -- hcm_per_seat
  WHEN EXISTS (SELECT FROM hcm_per_seat r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_seat_revision'
  WHEN EXISTS (SELECT FROM hcm_per_seat r WHERE (r.tenant_id,r.segment_id,r.segment_no) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_segment p WHERE (p.tenant_id,p.id,p.segment_no)=(r.tenant_id,r.segment_id,r.segment_no))) THEN 'fk_per_seat_segment'
  WHEN EXISTS (SELECT FROM hcm_per_seat r WHERE (r.tenant_id,r.superseded_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.superseded_by))) THEN 'fk_per_seat_successor'
  -- hcm_per_secret
  WHEN EXISTS (SELECT FROM hcm_per_secret r WHERE (r.tenant_id,r.batch_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_batch p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.batch_id))) THEN 'fk_per_secret_batch_id'
  WHEN EXISTS (SELECT FROM hcm_per_secret r WHERE (r.tenant_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.case_id))) THEN 'fk_per_secret_case_id'
  WHEN EXISTS (SELECT FROM hcm_per_secret r WHERE (r.tenant_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.command_id))) THEN 'fk_per_secret_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_secret r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_secret_person_id'
  WHEN EXISTS (SELECT FROM hcm_per_secret r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_secret_tenant_id'
  -- hcm_per_segment
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.department_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.department_id))) THEN 'fk_per_segment_department'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_segment_employment'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.exempt_ref) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.exempt_ref))) THEN 'fk_per_segment_exemption'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.org_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_org_units p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.org_id))) THEN 'fk_per_segment_org'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_segment_revision'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.supervisor_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.supervisor_id))) THEN 'fk_per_segment_supervisor'
  WHEN EXISTS (SELECT FROM hcm_per_segment r WHERE (r.tenant_id,r.employment_id,r.parent_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_segment p WHERE (p.tenant_id,p.employment_id,p.id)=(r.tenant_id,r.employment_id,r.parent_id))) THEN 'fk_per_segment_support'
  -- hcm_per_series
  WHEN EXISTS (SELECT FROM hcm_per_series r WHERE (r.tenant_id,r.counter_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_counter p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.counter_id))) THEN 'fk_per_series_counter'
  WHEN EXISTS (SELECT FROM hcm_per_series r WHERE (r.tenant_id,r.policy_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.policy_id))) THEN 'fk_per_series_policy'
  WHEN EXISTS (SELECT FROM hcm_per_series r WHERE (r.tenant_id,r.check_revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.check_revision_id))) THEN 'fk_per_series_review'
  -- hcm_per_slice
  WHEN EXISTS (SELECT FROM hcm_per_slice r WHERE (r.tenant_id,r.book_id,r.batch_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_batch p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.batch_id))) THEN 'fk_per_slice_batch'
  WHEN EXISTS (SELECT FROM hcm_per_slice r WHERE (r.tenant_id,r.primary_book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.primary_book_id))) THEN 'fk_per_slice_book'
  WHEN EXISTS (SELECT FROM hcm_per_slice r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_slice_scope'
  WHEN EXISTS (SELECT FROM hcm_per_slice r WHERE (r.tenant_id,r.segment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_segment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.segment_id))) THEN 'fk_per_slice_segment'
  -- hcm_per_slice_proof
  WHEN EXISTS (SELECT FROM hcm_per_slice_proof r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_slice_basis_book'
  WHEN EXISTS (SELECT FROM hcm_per_slice_proof r WHERE (r.tenant_id,r.pay_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_pay p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.pay_id))) THEN 'fk_per_slice_basis_pay'
  WHEN EXISTS (SELECT FROM hcm_per_slice_proof r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_slice_basis_revision'
  WHEN EXISTS (SELECT FROM hcm_per_slice_proof r WHERE (r.tenant_id,r.book_id,r.slice_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_slice p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.slice_id))) THEN 'fk_per_slice_basis_slice'
  WHEN EXISTS (SELECT FROM hcm_per_slice_proof r WHERE (r.tenant_id,r.use_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_staff_use p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.use_id))) THEN 'fk_per_slice_basis_use'
  -- hcm_per_staff_owner
  WHEN EXISTS (SELECT FROM hcm_per_staff_owner r WHERE (r.tenant_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.revision_id))) THEN 'fk_per_owner_revision'
  WHEN EXISTS (SELECT FROM hcm_per_staff_owner r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_owner_tenant'
  -- hcm_per_staff_use
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.identifier_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_identifier p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.identifier_id))) THEN 'fk_per_use_identity'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.replaced_by) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.replaced_by))) THEN 'fk_per_use_next'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.company_key,r.owner_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_staff_owner p WHERE (p.tenant_id,p.company_key,p.id)=(r.tenant_id,r.company_key,r.owner_id))) THEN 'fk_per_use_owner'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_use_person'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_use_revision'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_use_tenant'
  WHEN EXISTS (SELECT FROM hcm_per_staff_use r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_use_work'
  -- hcm_per_stewardship
  WHEN EXISTS (SELECT FROM hcm_per_stewardship r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_stewardship_binding_id'
  WHEN EXISTS (SELECT FROM hcm_per_stewardship r WHERE (r.tenant_id,r.end_command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.end_command_id))) THEN 'fk_per_stewardship_end_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_stewardship r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_stewardship_member_id'
  WHEN EXISTS (SELECT FROM hcm_per_stewardship r WHERE (r.tenant_id,r.start_command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.start_command_id))) THEN 'fk_per_stewardship_start_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_stewardship r WHERE (r.tenant_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_tenant_guard p WHERE (p.tenant_id)=(r.tenant_id))) THEN 'fk_per_stewardship_tenant_id'
  -- hcm_per_task_pool
  WHEN EXISTS (SELECT FROM hcm_per_task_pool r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_pool_binding'
  WHEN EXISTS (SELECT FROM hcm_per_task_pool r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_pool_member'
  WHEN EXISTS (SELECT FROM hcm_per_task_pool r WHERE (r.tenant_id,r.book_id,r.review_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_review p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.review_id))) THEN 'fk_per_pool_review'
  WHEN EXISTS (SELECT FROM hcm_per_task_pool r WHERE (r.tenant_id,r.book_id,r.task_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_task p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.task_id))) THEN 'fk_per_pool_task'
  -- hcm_per_term
  WHEN EXISTS (SELECT FROM hcm_per_term r WHERE (r.tenant_id,r.employment_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_employment p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.employment_id))) THEN 'fk_per_term_employment'
  WHEN EXISTS (SELECT FROM hcm_per_term r WHERE (r.tenant_id,r.origin_book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.origin_book_id,r.revision_id))) THEN 'fk_per_term_revision'
  -- hcm_per_upload
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.asset_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_asset p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.asset_id))) THEN 'fk_per_upload_asset_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.book_id,r.batch_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_batch p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.batch_id))) THEN 'fk_per_upload_batch_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id)=(r.binding_id))) THEN 'fk_per_upload_binding_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_upload_book_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.book_id,r.command_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_command p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.command_id))) THEN 'fk_per_upload_command_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.member_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_memberships p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.member_id))) THEN 'fk_per_upload_member_id'
  WHEN EXISTS (SELECT FROM hcm_per_upload r WHERE (r.tenant_id,r.book_id,r.root_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_upload p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.root_id))) THEN 'fk_per_upload_root_id'
  -- hcm_per_view_log
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.asset_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_asset p WHERE (p.tenant_id,p.id,p.secret_id)=(r.tenant_id,r.asset_id,r.secret_id))) THEN 'fk_per_view_document'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.asset_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_asset p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.asset_id))) THEN 'fk_per_view_log_asset_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.binding_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_person_binding p WHERE (p.id,p.user_id)=(r.binding_id,r.user_id))) THEN 'fk_per_view_log_binding_id_user_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_book p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.book_id))) THEN 'fk_per_view_log_book_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.case_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_case p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.case_id))) THEN 'fk_per_view_log_case_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.case_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.case_id,p.id)=(r.tenant_id,r.book_id,r.case_id,r.revision_id))) THEN 'fk_per_view_log_case_id_revision_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.person_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_person p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.person_id))) THEN 'fk_per_view_log_person_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.pool_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_task_pool p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.pool_id))) THEN 'fk_per_view_log_pool_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.review_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_review p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.review_id))) THEN 'fk_per_view_log_review_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.revision_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_revision p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.revision_id))) THEN 'fk_per_view_log_revision_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.secret_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_secret p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.secret_id))) THEN 'fk_per_view_log_secret_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.task_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_task p WHERE (p.tenant_id,p.book_id,p.id)=(r.tenant_id,r.book_id,r.task_id))) THEN 'fk_per_view_log_task_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.user_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM sys_users p WHERE (p.tenant_id,p.id)=(r.tenant_id,r.user_id))) THEN 'fk_per_view_log_user_id'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.pool_id,r.review_id,r.generation,r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_task_pool p WHERE (p.tenant_id,p.book_id,p.id,p.review_id,p.generation,p.binding_id)=(r.tenant_id,r.book_id,r.pool_id,r.review_id,r.generation,r.binding_id))) THEN 'fk_per_view_review_pool'
  WHEN EXISTS (SELECT FROM hcm_per_view_log r WHERE (r.tenant_id,r.book_id,r.pool_id,r.task_id,r.binding_id) IS NOT NULL
   AND NOT EXISTS (SELECT FROM hcm_per_task_pool p WHERE (p.tenant_id,p.book_id,p.id,p.task_id,p.binding_id)=(r.tenant_id,r.book_id,r.pool_id,r.task_id,r.binding_id))) THEN 'fk_per_view_task_pool'
 END INTO missing;
 IF missing IS NOT NULL THEN
  RAISE EXCEPTION '恢复的人事引用缺少原件' USING ERRCODE='23503',CONSTRAINT=missing;
 END IF;
END
$references$;
