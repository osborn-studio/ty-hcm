-- 0003。账套为空的企业级命令也必须满足请求唯一性。
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_command_request ON hcm_command
    (tenant_id, (COALESCE(book_id,0)), actor_key, action_code, object_key, request_key);

DO $workflow$
BEGIN
    -- 发布顺序和审批规则有效期。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_flow_rule'::regclass AND conname = 'ck_hcm_flow_rule_check') THEN
        ALTER TABLE hcm_flow_rule ADD CONSTRAINT ck_hcm_flow_rule_check
            CHECK (id > 0 AND version > 0 AND revision_no > 0 AND published_by BETWEEN 1 AND 4294967295
                AND valid_from < valid_until AND jsonb_typeof(nodes)='array' AND jsonb_array_length(nodes)>0);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_flow_rule'::regclass AND conname = 'fk_hcm_flow_rule_book') THEN
        ALTER TABLE hcm_flow_rule ADD CONSTRAINT fk_hcm_flow_rule_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;

    -- 原单更正必须位于同一企业账套。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_case'::regclass AND conname = 'ck_hcm_case_check') THEN
        ALTER TABLE hcm_case ADD CONSTRAINT ck_hcm_case_check
            CHECK (id > 0 AND version > 0 AND current_no>0 AND (correction_of_id IS NULL OR correction_of_id<>id));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_case'::regclass AND conname = 'fk_hcm_case_book') THEN
        ALTER TABLE hcm_case ADD CONSTRAINT fk_hcm_case_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_case'::regclass AND conname = 'fk_hcm_case_parent') THEN
        ALTER TABLE hcm_case ADD CONSTRAINT fk_hcm_case_parent
            FOREIGN KEY (tenant_id,book_id,correction_of_id) REFERENCES hcm_case(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_case'::regclass AND conname = 'fk_hcm_case_current') THEN
        ALTER TABLE hcm_case ADD CONSTRAINT fk_hcm_case_current
            FOREIGN KEY (tenant_id,book_id,id,current_no) REFERENCES hcm_revision(tenant_id,book_id,case_id,revision_no) DEFERRABLE INITIALLY DEFERRED;
    END IF;

    -- 前序修订必须指向同一原单，送审时身份和快照齐备。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'ck_hcm_revision_check') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT ck_hcm_revision_check
            CHECK (id > 0 AND version > 0 AND revision_no > 0 AND owner_member_id BETWEEN 1 AND 4294967295
                AND (revision_no=1)=(previous_id IS NULL) AND (previous_id IS NULL OR previous_id <> id)
                AND approval_state IN ('DRAFT','VOID','PENDING','BLOCKED','RETURNED','WITHDRAWN','APPROVED')
                AND (approval_state IN ('PENDING','BLOCKED'))=(current_step IS NOT NULL)
                AND (current_step IS NULL OR current_step>0)
                AND (approval_state IN ('DRAFT','VOID') OR (submitted_at IS NOT NULL AND snapshot IS NOT NULL
                     AND flow_rule_id IS NOT NULL AND submitter_binding_id IS NOT NULL AND accept_no IS NOT NULL))
                AND (approval_state <> 'RETURNED' OR NULLIF(btrim(decision_reason),'') IS NOT NULL));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_book') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_case') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_case
            FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_previous') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_previous
            FOREIGN KEY (tenant_id,book_id,case_id,previous_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_owner') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_owner
            FOREIGN KEY (owner_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_submitter') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_submitter
            FOREIGN KEY (submitter_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_revision'::regclass AND conname = 'fk_hcm_revision_flow') THEN
        ALTER TABLE hcm_revision ADD CONSTRAINT fk_hcm_revision_flow
            FOREIGN KEY (tenant_id,book_id,flow_rule_id) REFERENCES hcm_flow_rule(tenant_id,book_id,id);
    END IF;

    -- 原件引用限定业务修订和文件版本。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_file_ref'::regclass AND conname = 'ck_hcm_file_ref_check') THEN
        ALTER TABLE hcm_file_ref ADD CONSTRAINT ck_hcm_file_ref_check
            CHECK (id>0 AND version>0 AND file_id BETWEEN 1 AND 4294967295 AND char_length(content_digest)=64);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_file_ref'::regclass AND conname = 'fk_hcm_file_ref_book') THEN
        ALTER TABLE hcm_file_ref ADD CONSTRAINT fk_hcm_file_ref_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_file_ref'::regclass AND conname = 'fk_hcm_file_ref_revision') THEN
        ALTER TABLE hcm_file_ref ADD CONSTRAINT fk_hcm_file_ref_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;

    -- 待办、目标角色及委托指向同一账套或企业。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'ck_hcm_task_check') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT ck_hcm_task_check
            CHECK (id>0 AND version>0 AND generation>0 AND step_no>0 AND state IN ('OPEN','BLOCKED','APPROVED','RETURNED','CLOSED')
                AND (state <> 'OPEN' OR (principal_member_id IS NOT NULL AND assignee_member_id IS NOT NULL AND assignee_binding_id IS NOT NULL))
                AND (principal_member_id IS NULL OR principal_member_id BETWEEN 1 AND 4294967295)
                AND (assignee_member_id IS NULL OR assignee_member_id BETWEEN 1 AND 4294967295)
                AND (handled_by IS NULL OR handled_by BETWEEN 1 AND 4294967295)
                AND (state <> 'RETURNED' OR NULLIF(btrim(reason),'') IS NOT NULL));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'fk_hcm_task_book') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT fk_hcm_task_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'fk_hcm_task_revision') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT fk_hcm_task_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'fk_hcm_task_role') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT fk_hcm_task_role
            FOREIGN KEY (tenant_id,role_id) REFERENCES hcm_role_profile(tenant_id,role_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'fk_hcm_task_assignee') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT fk_hcm_task_assignee
            FOREIGN KEY (assignee_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_task'::regclass AND conname = 'fk_hcm_task_delegation') THEN
        ALTER TABLE hcm_task ADD CONSTRAINT fk_hcm_task_delegation
            FOREIGN KEY (tenant_id,book_id,delegation_id) REFERENCES hcm_delegation(tenant_id,book_id,id);
    END IF;

    -- 企业级受理事件允许空账套，真实账套均要求同企业。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_command'::regclass AND conname = 'ck_hcm_command_check') THEN
        ALTER TABLE hcm_command ADD CONSTRAINT ck_hcm_command_check
            CHECK (id>0 AND tenant_id BETWEEN 1 AND 4294967295 AND request_key ~ '^[!-~]{1,128}$'
                AND char_length(request_digest)=64 AND outcome IN ('ACCEPTED','BLOCKED','COMPLETED'));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_command'::regclass AND conname = 'fk_hcm_command_book') THEN
        ALTER TABLE hcm_command ADD CONSTRAINT fk_hcm_command_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;

    -- 回执必须完整，终止意图阻断再次进入执行队列。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_execution'::regclass AND conname = 'ck_hcm_execution_check') THEN
        ALTER TABLE hcm_execution ADD CONSTRAINT ck_hcm_execution_check
            CHECK (id>0 AND version>0 AND attempt_no>=0 AND owner_member_id BETWEEN 1 AND 4294967295
                AND state IN ('READY','CHECKING','BLOCKED','APPLIED','TERMINATED')
                AND (terminate_command_id IS NULL)=(terminate_requested_at IS NULL)
                AND (terminate_command_id IS NULL OR state IN ('BLOCKED','TERMINATED','APPLIED'))
                AND (state IN ('APPLIED','TERMINATED'))=(finished_at IS NOT NULL)
                AND (state<>'APPLIED' OR (receipt_key IS NOT NULL AND result_ref IS NOT NULL))
                AND (state<>'TERMINATED' OR evidence_ref IS NOT NULL)
                AND char_length(input_digest)=64);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_execution'::regclass AND conname = 'fk_hcm_execution_book') THEN
        ALTER TABLE hcm_execution ADD CONSTRAINT fk_hcm_execution_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_execution'::regclass AND conname = 'fk_hcm_execution_revision') THEN
        ALTER TABLE hcm_execution ADD CONSTRAINT fk_hcm_execution_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_execution'::regclass AND conname = 'fk_hcm_execution_initiator') THEN
        ALTER TABLE hcm_execution ADD CONSTRAINT fk_hcm_execution_initiator
            FOREIGN KEY (initiator_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_execution'::regclass AND conname = 'fk_hcm_execution_termination') THEN
        ALTER TABLE hcm_execution ADD CONSTRAINT fk_hcm_execution_termination
            FOREIGN KEY (tenant_id,book_id,terminate_command_id) REFERENCES hcm_command(tenant_id,book_id,id);
    END IF;

    -- 可回查的受理号和审计事件必须属于同企业及适用账套。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_event'::regclass AND conname = 'ck_hcm_event_check') THEN
        ALTER TABLE hcm_event ADD CONSTRAINT ck_hcm_event_check
            CHECK (id>0 AND tenant_id BETWEEN 1 AND 4294967295
                AND (previous_version IS NULL OR previous_version>0) AND (new_version IS NULL OR new_version>0));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_event'::regclass AND conname = 'fk_hcm_event_book') THEN
        ALTER TABLE hcm_event ADD CONSTRAINT fk_hcm_event_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_event'::regclass AND conname = 'fk_hcm_event_command') THEN
        ALTER TABLE hcm_event ADD CONSTRAINT fk_hcm_event_command
            FOREIGN KEY (tenant_id,command_id) REFERENCES hcm_command(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_event'::regclass AND conname = 'fk_hcm_event_scope') THEN
        ALTER TABLE hcm_event ADD CONSTRAINT fk_hcm_event_scope
            FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id);
    END IF;

END
$workflow$;
