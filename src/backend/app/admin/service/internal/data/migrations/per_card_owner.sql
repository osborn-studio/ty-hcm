-- 合拆仅共享一份原主整卡。所有新增引用先按密文行串行，查阅者仍须记真实原主。
CREATE OR REPLACE FUNCTION per_profile_owner() RETURNS trigger LANGUAGE plpgsql AS $card$
DECLARE
 key_id bigint;
 owner_id bigint;
 is_card boolean := false;
BEGIN
 IF TG_TABLE_NAME='hcm_per_secret' THEN
  IF num_nonnulls(NEW.case_id,NEW.batch_id,NEW.command_id,NEW.person_id)=0 THEN RETURN NEW; END IF;
  IF OLD.person_id IS NOT NULL AND NEW.person_id IS DISTINCT FROM OLD.person_id THEN
   RAISE EXCEPTION 'PER_SECRET_OWNER' USING ERRCODE='23503';
  END IF;
  key_id:=NEW.id;
 ELSE
  IF NEW.secret_id IS NULL OR NEW.person_id IS NULL THEN RETURN NEW; END IF;
  key_id:=NEW.secret_id;
  SELECT person_id,item='CARD' INTO owner_id,is_card FROM hcm_per_secret
   WHERE tenant_id=NEW.tenant_id AND id=key_id FOR NO KEY UPDATE;
  IF owner_id IS NOT NULL AND owner_id<>NEW.person_id THEN
   -- 只认本事务结束的那一版和同一原单的有效合并，已撤销或以后再次合并不能重用。
   IF TG_TABLE_NAME='hcm_per_profile' AND TG_OP='INSERT' AND is_card THEN
    IF NEW.field_code='CARD' AND NEW.active_until IS NULL AND EXISTS (
     SELECT FROM hcm_per_profile orig
     JOIN hcm_per_secret s ON (s.tenant_id,s.id,s.person_id)=(orig.tenant_id,orig.secret_id,orig.person_id)
     JOIN hcm_per_resolution m ON (m.tenant_id,m.old_person_id)=(orig.tenant_id,orig.person_id)
     JOIN hcm_per_person a ON (a.tenant_id,a.id,a.canonical_id)=(m.tenant_id,m.old_person_id,m.new_person_id)
     JOIN hcm_per_person b ON (b.tenant_id,b.id)=(m.tenant_id,m.new_person_id)
     JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.id)=(m.tenant_id,m.book_id,m.revision_id)
     JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id,c.current_no)=(r.tenant_id,r.book_id,r.case_id,r.revision_no)
     JOIN hcm_execution x ON (x.tenant_id,x.book_id,x.revision_id)=(r.tenant_id,r.book_id,r.id)
     WHERE (orig.tenant_id,orig.person_id,orig.secret_id)=(NEW.tenant_id,owner_id,key_id)
      AND orig.field_code='CARD' AND orig.active_until=NEW.active_from AND orig.xmin=pg_current_xact_id()::xid
      AND orig.active_from<orig.active_until
      AND EXISTS (SELECT FROM hcm_per_retention u
       WHERE (u.tenant_id,u.profile_id,u.secret_id)=(orig.tenant_id,orig.id,key_id)
        AND u.employment_id IS NOT NULL AND u.scope_key='profile:'||u.employment_id||':CARD'
        AND u.state='OPEN' AND u.closed_at IS NULL AND u.from_at<=NEW.active_from
        AND (u.use_until IS NULL OR u.use_until>NEW.active_from) AND (u.due_at IS NULL OR u.due_at>NEW.active_from))
      AND s.erase_state='OPEN' AND s.purged_at IS NULL AND s.cipher IS NOT NULL
      AND m.kind='MERGE' AND (m.revision_id,m.new_person_id)=(NEW.revision_id,NEW.person_id)
      AND a.state='MERGED' AND b.state='ACTIVE' AND b.canonical_id IS NULL
      AND c.business_code='PER' AND r.form_key='resolution' AND r.approval_state='APPROVED'
      AND x.state IN ('CHECKING','APPLIED') AND x.attempt_no>0
      AND NOT EXISTS (SELECT FROM hcm_per_resolution later WHERE later.tenant_id=m.tenant_id
       AND later.kind='SPLIT' AND later.new_person_id=m.old_person_id AND later.id>m.id)
      AND NOT EXISTS (SELECT FROM hcm_per_profile p WHERE (p.tenant_id,p.person_id,p.field_code)=
       (orig.tenant_id,owner_id,'CARD') AND p.edition>orig.edition)
      AND NOT EXISTS (SELECT FROM hcm_per_profile p WHERE (p.tenant_id,p.revision_id,p.field_code)=
       (NEW.tenant_id,NEW.revision_id,'CARD'))
     FOR SHARE OF orig,m,a,b,r,c,x
    ) THEN RETURN NEW; END IF;
   END IF;
   RAISE EXCEPTION 'PER_PROFILE_OWNER' USING ERRCODE='23503';
  END IF;
 END IF;

 -- 合法合并引用不应挡住原主核看或按已批准清单拆回。查阅记录本人仍必须等于密文原主。
 IF NEW.person_id IS NOT NULL AND (EXISTS(
  SELECT FROM hcm_per_profile p WHERE p.tenant_id=NEW.tenant_id AND p.secret_id=key_id AND p.person_id<>NEW.person_id
   AND NOT (is_card AND owner_id IS NOT NULL AND owner_id=NEW.person_id AND p.field_code='CARD' AND EXISTS (
    SELECT FROM hcm_per_resolution m WHERE (m.tenant_id,m.revision_id,m.old_person_id,m.new_person_id)=
     (p.tenant_id,p.revision_id,owner_id,p.person_id) AND m.kind='MERGE')))
  OR EXISTS(SELECT FROM hcm_per_view_log v WHERE v.tenant_id=NEW.tenant_id AND v.secret_id=key_id AND v.person_id<>NEW.person_id)) THEN
  RAISE EXCEPTION 'PER_MATERIAL_OWNER' USING ERRCODE='23503';
 END IF;
 RETURN NEW;
END
$card$;
