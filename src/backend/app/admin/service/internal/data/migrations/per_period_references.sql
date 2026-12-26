-- 本组新增约束只供合成库试装。
-- 号主一经建立只读，修订必须能在本企业回查。
DO $owner$
BEGIN
 IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_staff_owner'::regclass AND conname='fk_per_owner_tenant') THEN
  ALTER TABLE hcm_per_staff_owner
   ADD CONSTRAINT fk_per_owner_tenant FOREIGN KEY(tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
   ADD CONSTRAINT fk_per_owner_revision FOREIGN KEY(tenant_id,revision_id) REFERENCES hcm_revision(tenant_id,id);
  CREATE TRIGGER per_owner_history BEFORE UPDATE OR DELETE ON hcm_per_staff_owner
   FOR EACH ROW EXECUTE FUNCTION per_material_history();
 END IF;
END $owner$;
-- 号段按企业绑定已有计数器，重核不能回退已核、已发水位。
DO $reserve$
BEGIN
 IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_series'::regclass AND conname='ck_per_series_range') THEN
  ALTER TABLE hcm_per_series
   ADD CONSTRAINT ck_per_series_range CHECK(prefix ~ '^[A-Z]+$' AND verified_max BETWEEN 0 AND 99999
      AND max_issued BETWEEN 0 AND verified_max AND last_seq>=0 AND generation>0
      AND state IN ('NORMAL','FROZEN','RECHECK','EXHAUSTED')),
   ADD CONSTRAINT fk_per_series_counter FOREIGN KEY(tenant_id,counter_id) REFERENCES hcm_per_counter(tenant_id,id),
   ADD CONSTRAINT fk_per_series_policy FOREIGN KEY(tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id),
   ADD CONSTRAINT fk_per_series_review FOREIGN KEY(tenant_id,check_revision_id) REFERENCES hcm_revision(tenant_id,id);
  -- 保留公司归属和累计已发下限，原计数器的触发器照常运行。
  CREATE FUNCTION per_preserve_sequence() RETURNS trigger LANGUAGE plpgsql AS $$
  BEGIN
   IF TG_OP='DELETE' OR (TG_OP='UPDATE' AND ((NEW.tenant_id,NEW.id,NEW.company_key) IS DISTINCT FROM (OLD.tenant_id,OLD.id,OLD.company_key)
      OR NEW.max_issued<OLD.max_issued OR NEW.verified_max<OLD.verified_max
      OR NEW.last_seq<OLD.last_seq OR NEW.generation<OLD.generation)) THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='PER_SEQUENCE_REWIND';
   END IF;
   -- 核对已有计数器。正常发号在同一事务中推进两项水位和序列。
   IF NEW.verified_max<(SELECT c.next_value-1 FROM hcm_per_counter c
       WHERE c.tenant_id=NEW.tenant_id AND c.id=NEW.counter_id FOR SHARE) THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='PER_COUNTER_AHEAD';
   END IF;
   RETURN NEW;
  END $$;
  CREATE TRIGGER per_sequence_guard BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_series FOR EACH ROW EXECUTE FUNCTION per_preserve_sequence();
  -- 一张原单、一个修订、一份保留数。
  ALTER TABLE hcm_per_number_hold
   ADD CONSTRAINT ck_per_hold_owner CHECK(state IN ('WAITING','RESERVED','USED','RETURNED')
    AND (state<>'USED' OR owner_id IS NOT NULL) AND (state IN ('USED','RETURNED'))=(ended_at IS NOT NULL)
    AND accept_seq>0 AND generation>0),
   ADD CONSTRAINT fk_per_number_series FOREIGN KEY(tenant_id,series_id) REFERENCES hcm_per_series(tenant_id,id),
   ADD CONSTRAINT fk_per_number_owner FOREIGN KEY(tenant_id,owner_id) REFERENCES hcm_per_staff_owner(tenant_id,id),
   ADD CONSTRAINT fk_per_number_revision FOREIGN KEY(tenant_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,case_id,id);
 END IF;
END $reserve$;

-- 号主和号段的公司均不可改。用毕不能选用本企业另一公司的号主。
DO $held$
BEGIN
 IF EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_number_hold'::regclass AND tgname='per_held_owner') THEN RETURN; END IF;
 CREATE FUNCTION per_number_company() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF EXISTS (SELECT FROM hcm_per_series s JOIN hcm_per_staff_owner o ON o.tenant_id=s.tenant_id
    WHERE s.tenant_id=NEW.tenant_id AND s.id=NEW.series_id AND o.id=NEW.owner_id AND s.company_key<>o.company_key) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='PER_OWNER_COMPANY';
  END IF;
  RETURN NEW;
 END $$;
 CREATE TRIGGER per_held_owner BEFORE INSERT OR UPDATE ON hcm_per_number_hold
  FOR EACH ROW EXECUTE FUNCTION per_number_company();
END $held$;

-- 编制和待遇采用同一左闭右开日期口径，换版不删除原记录。
DO $periods$
BEGIN
 IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_capacity'::regclass AND conname='ex_per_capacity_post') THEN
  ALTER TABLE hcm_per_capacity
   ADD CONSTRAINT fk_per_capacity_tenant FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
   ADD CONSTRAINT fk_per_capacity_org FOREIGN KEY (tenant_id,org_id) REFERENCES sys_org_units(tenant_id,id),
   ADD CONSTRAINT fk_per_capacity_policy FOREIGN KEY (tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id),
   ADD CONSTRAINT fk_per_capacity_next FOREIGN KEY (tenant_id,superseded_by) REFERENCES hcm_per_policy(tenant_id,id),
   ADD CONSTRAINT ck_per_capacity_dates CHECK (limit_count>=0 AND (valid_until IS NULL OR valid_from<valid_until)),
   ADD CONSTRAINT ex_per_capacity_post EXCLUDE USING gist (tenant_id WITH =,company_key WITH =,
    org_id WITH =,position_key WITH =,daterange(valid_from,valid_until,'[)') WITH &&) WHERE (superseded_by IS NULL);
  -- 待遇只存密封引用，办理账套必须与原修订一致。
  ALTER TABLE hcm_per_pay
   ADD CONSTRAINT fk_per_pay_tenant FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
   ADD CONSTRAINT fk_per_pay_policy FOREIGN KEY (tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id),
   ADD CONSTRAINT fk_per_pay_amount FOREIGN KEY (tenant_id,amount_id) REFERENCES hcm_per_secret(tenant_id,id),
   ADD CONSTRAINT fk_per_pay_work FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
   ADD CONSTRAINT fk_per_pay_revision FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
   ADD CONSTRAINT fk_per_pay_next FOREIGN KEY (tenant_id,replaced_by) REFERENCES hcm_revision(tenant_id,id),
   ADD CONSTRAINT ck_per_pay_dates CHECK (valid_until IS NULL OR valid_from<valid_until),
   ADD CONSTRAINT ex_per_pay_work EXCLUDE USING gist (tenant_id WITH =,employment_id WITH =,
    daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL);
  -- 撤销前的事实仍能按时刻回查。
  ALTER TABLE hcm_per_period_lock
   ADD CONSTRAINT fk_per_lock_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
   ADD CONSTRAINT fk_per_lock_policy FOREIGN KEY (tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id),
   ADD CONSTRAINT ck_per_lock_dates CHECK ((valid_until IS NULL OR valid_from<valid_until)
    AND (revoked_at IS NULL OR revoked_at>=activated_at)),
   ADD CONSTRAINT ex_per_lock_active EXCLUDE USING gist (tenant_id WITH =,book_id WITH =,company_key WITH =,
    business_code WITH =,daterange(valid_from,valid_until,'[)') WITH &&) WHERE (revoked_at IS NULL);
 END IF;
END $periods$;

-- 核对原号的公司、工作、岗位依据与签发事实，不切换席位键。
DO $history$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_staff_use'::regclass AND conname='ex_per_use_work') THEN RETURN; END IF;
 ALTER TABLE hcm_per_employment
  ADD CONSTRAINT ex_per_employer_dates EXCLUDE USING gist (tenant_id WITH =,person_id WITH =,employer_key WITH =,
   daterange(valid_from,valid_until,'[)') WITH &&);
 ALTER TABLE hcm_per_staff_owner ADD CONSTRAINT ux_per_owner_company UNIQUE (tenant_id,company_key,id);
 -- 当前根与永久号主分别引用，对号主额外限定公司。
 ALTER TABLE hcm_per_staff_use
  ADD CONSTRAINT fk_per_use_tenant FOREIGN KEY(tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_use_person FOREIGN KEY(tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id),
  ADD CONSTRAINT fk_per_use_work FOREIGN KEY(tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id),
  ADD CONSTRAINT fk_per_use_owner FOREIGN KEY(tenant_id,company_key,owner_id) REFERENCES hcm_per_staff_owner(tenant_id,company_key,id),
  ADD CONSTRAINT fk_per_use_identity FOREIGN KEY(tenant_id,identifier_id) REFERENCES hcm_per_identifier(tenant_id,id),
  ADD CONSTRAINT fk_per_use_revision FOREIGN KEY(tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_use_next FOREIGN KEY(tenant_id,replaced_by) REFERENCES hcm_revision(tenant_id,id),
  -- 两条主号轴独立排他，别号只保留历史链接。
  ADD CONSTRAINT ck_per_use_role CHECK(role IN ('COMPANY','WORK','ALIAS') AND (role<>'WORK' OR employment_id IS NOT NULL)
    AND (valid_until IS NULL OR valid_from<valid_until)),
  ADD CONSTRAINT ex_per_use_work EXCLUDE USING gist (tenant_id WITH =,employment_id WITH =,
   daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL AND role='WORK'),
  ADD CONSTRAINT ex_per_use_company EXCLUDE USING gist (tenant_id WITH =,person_id WITH =,company_key WITH =,
   daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL AND role='COMPANY');

 -- 岗位所在组织版本必须确属本企业本组织。
 ALTER TABLE hcm_org_version ADD CONSTRAINT ux_per_post_org UNIQUE(tenant_id,org_id,id);
 ALTER TABLE sys_positions ADD CONSTRAINT ux_per_post_position UNIQUE(tenant_id,id);
 ALTER TABLE hcm_per_post_version
  ADD CONSTRAINT fk_per_post_tenant FOREIGN KEY(tenant_id) REFERENCES hcm_tenant_guard(tenant_id),
  ADD CONSTRAINT fk_per_post_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_post_org FOREIGN KEY(tenant_id,org_id) REFERENCES sys_org_units(tenant_id,id),
  ADD CONSTRAINT fk_per_post_version FOREIGN KEY(tenant_id,org_id,org_version_id) REFERENCES hcm_org_version(tenant_id,org_id,id),
  ADD CONSTRAINT fk_per_post_department FOREIGN KEY(tenant_id,department_id) REFERENCES sys_org_units(tenant_id,id),
  ADD CONSTRAINT fk_per_post_position FOREIGN KEY(tenant_id,position_id) REFERENCES sys_positions(tenant_id,id),
  ADD CONSTRAINT fk_per_post_policy FOREIGN KEY(tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id),
  ADD CONSTRAINT fk_per_post_next FOREIGN KEY(tenant_id,replaced_by) REFERENCES hcm_per_policy(tenant_id,id),
  -- 岗位跟随组织，额度键跨账套唯一。
  ADD CONSTRAINT ck_per_post_dates CHECK (valid_until IS NULL OR valid_from<valid_until),
  ADD CONSTRAINT ex_per_post_position EXCLUDE USING gist (tenant_id WITH =,company_key WITH =,org_id WITH =,
   position_key WITH =,daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL),
  ADD CONSTRAINT ex_per_post_quota EXCLUDE USING gist (tenant_id WITH =,quota_key WITH =,
   daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL);

 -- 片和修订属于签发账套，工作主号与待遇在整段签发日期上均须有效。
 ALTER TABLE hcm_per_slice_proof
  ADD CONSTRAINT fk_per_slice_basis_book FOREIGN KEY(tenant_id,book_id) REFERENCES hcm_book(tenant_id,id),
  ADD CONSTRAINT fk_per_slice_basis_slice FOREIGN KEY(tenant_id,book_id,slice_id) REFERENCES hcm_per_slice(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_slice_basis_revision FOREIGN KEY(tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id),
  ADD CONSTRAINT fk_per_slice_basis_pay FOREIGN KEY(tenant_id,pay_id) REFERENCES hcm_per_pay(tenant_id,id),
  ADD CONSTRAINT fk_per_slice_basis_use FOREIGN KEY(tenant_id,use_id) REFERENCES hcm_per_staff_use(tenant_id,id);
 -- 缺失对象由复合外键处理，这里只检查存在但语义错配的情况。
 CREATE FUNCTION per_proof_versions() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  -- 对应的期间和工作在签发完成前不得被并发改变。
  PERFORM 1 FROM hcm_per_staff_use WHERE tenant_id=NEW.tenant_id AND id=NEW.use_id FOR SHARE;
  PERFORM 1 FROM hcm_per_pay WHERE tenant_id=NEW.tenant_id AND id=NEW.pay_id FOR SHARE;
  PERFORM 1 FROM hcm_per_slice s JOIN hcm_per_segment g ON g.tenant_id=s.tenant_id AND g.id=s.segment_id
   WHERE (s.tenant_id,s.book_id,s.id)=(NEW.tenant_id,NEW.book_id,NEW.slice_id) FOR SHARE OF s,g;
  -- 锁定依据后，再核对工作归属和签发区间。
  IF EXISTS (SELECT FROM hcm_per_slice s JOIN hcm_per_segment g ON g.tenant_id=s.tenant_id AND g.id=s.segment_id
     JOIN hcm_per_staff_use u ON u.tenant_id=s.tenant_id AND u.id=NEW.use_id
     JOIN hcm_per_pay p ON p.tenant_id=s.tenant_id AND p.id=NEW.pay_id
     WHERE (s.tenant_id,s.book_id,s.id)=(NEW.tenant_id,NEW.book_id,NEW.slice_id)
     AND (u.role<>'WORK' OR u.employment_id IS DISTINCT FROM g.employment_id OR p.employment_id<>g.employment_id
      OR NOT daterange(s.from_day,s.until_day,'[)') <@ daterange(u.valid_from,u.valid_until,'[)')
      OR NOT daterange(s.from_day,s.until_day,'[)') <@ daterange(p.valid_from,p.valid_until,'[)'))) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='PER_SLICE_SCOPE';
  END IF;
  RETURN NEW;
 END $$;
 -- 签发时校验归属，签发后仅允许追加其他片。
 CREATE TRIGGER per_slice_scope BEFORE INSERT ON hcm_per_slice_proof FOR EACH ROW EXECUTE FUNCTION per_proof_versions();
 CREATE TRIGGER per_slice_history BEFORE UPDATE OR DELETE ON hcm_per_slice_proof FOR EACH ROW EXECUTE FUNCTION per_material_history();
END $history$;

-- 兼容列可以为空，写值时必须保留对应原件及企业归属。
DO $legacy$
BEGIN
 IF EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_policy'::regclass AND conname='fk_per_policy_closed') THEN RETURN; END IF;
 ALTER TABLE hcm_per_policy
  ADD CONSTRAINT fk_per_policy_closed FOREIGN KEY(tenant_id,closed_by) REFERENCES hcm_per_policy(tenant_id,id),
  ADD CONSTRAINT fk_per_policy_maker FOREIGN KEY(maker_binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT fk_per_policy_checker FOREIGN KEY(checker_binding_id) REFERENCES hcm_person_binding(id),
  ADD CONSTRAINT ck_per_policy_extension CHECK(version>0 AND state IN ('LEGACY','REQUESTED','CONFIRMED','DECLINED','VOIDED'));
 ALTER TABLE hcm_per_segment
  ADD CONSTRAINT fk_per_segment_department FOREIGN KEY(tenant_id,department_id) REFERENCES sys_org_units(tenant_id,id),
  ADD CONSTRAINT fk_per_segment_supervisor FOREIGN KEY(tenant_id,supervisor_id) REFERENCES hcm_per_person(tenant_id,id),
  ADD CONSTRAINT fk_per_segment_exemption FOREIGN KEY(tenant_id,exempt_ref) REFERENCES hcm_per_secret(tenant_id,id),
  ADD CONSTRAINT ck_per_segment_exemption CHECK(NOT seat_exempt OR exempt_ref IS NOT NULL);
 -- 不触碰三列唯一或原席位历史触发器。
 ALTER TABLE hcm_per_seat
  ADD CONSTRAINT fk_per_seat_successor FOREIGN KEY(tenant_id,superseded_by) REFERENCES hcm_revision(tenant_id,id),
  ADD CONSTRAINT ck_per_seat_slice CHECK(slice_no>0);
END $legacy$;
