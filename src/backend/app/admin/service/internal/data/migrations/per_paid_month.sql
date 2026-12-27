-- 月件只作实付依据。覆盖日、核准差额和当次投递必须来自同一登记证据。
CREATE OR REPLACE FUNCTION per_paid_month(f hcm_per_followup,h hcm_per_handoff,p hcm_per_handoff,d hcm_per_delivery)
 RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT f.kind='PAID' AND f.from_day IS NOT NULL AND f.until_day=f.from_day+1
  AND p.source_item=f.origin_line_key AND p.period_key IN (to_char(f.from_day,'YYYY-MM'),to_char(f.from_day,'YYYYMM'))
  AND p.receipt_ref ~ '[^[:space:]]' AND h.payload_ref NOT IN (p.payload_ref,f.proof_ref)
  AND f.correction_key ~ '[^[:space:]]' AND h.payload_ref ~ '[^[:space:]]'
  AND EXISTS (SELECT FROM hcm_per_evidence e
   WHERE (e.tenant_id,e.book_id,e.revision_id,e.command_id,e.followup_id,e.edition)=
         (f.tenant_id,f.book_id,f.revision_id,d.command_id,f.id,f.edition)
    AND e.proof_kind='REGISTER' AND e.proof_key=h.instruction_key AND e.event_key=e.proof_key AND e.digest=d.payload_digest
    AND e.basis @> jsonb_build_object('day',h.period_key,'item',f.item_key,'work',f.employment_id,
      'source',h.source_item,'instruction',h.instruction_key,'edition',f.edition,'target',d.target_ref,'proof',f.proof_ref,
      'legacy',jsonb_build_object('handoff',p.id,'receipt',p.receipt_ref),
      'change',jsonb_build_object('paidBasis',p.id,'difference',h.payload_ref,'key',f.correction_key,
        'prior',coalesce(f.prior_id,0),'edition',f.edition-1))
    AND jsonb_typeof(e.basis#>'{legacy,proof}')='string' AND e.basis#>>'{legacy,proof}' ~ '[^[:space:]]'
    AND (e.basis->'legacy' @> '{"state":"CLOSED","difference":""}' OR
         e.basis->'legacy' @> jsonb_build_object('state','OPEN','difference',h.payload_ref)))
  AND (f.edition=1 OR EXISTS(SELECT FROM hcm_per_handoff prev WHERE prev.id=h.prior_id
    AND prev.kind='ADJUST' AND prev.paid_basis_id=p.id))
$guard$;

 -- 事项版次与交接前件各自追溯，不把中间人工办理误认成交接。
 CREATE OR REPLACE FUNCTION per_action_chain(f hcm_per_followup) RETURNS void LANGUAGE plpgsql AS $fn$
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
    AND p.state='CONFIRMED' AND (p.tenant_id,p.book_id,p.employment_id)=(h.tenant_id,h.book_id,h.employment_id)
    AND (p.format_code='PER_DAY' AND p.period_key=h.period_key
      OR p.format_code='LEGACY' AND per_paid_month(f,h,p,d))) THEN
   RAISE EXCEPTION '未指向同日实际单发依据' USING ERRCODE='23514';
  END IF;
 END $fn$;

-- 旧目录升级与恢复都按同一规则重新核对原件。
DO $recheck$
BEGIN
 PERFORM per_action_chain(f) FROM hcm_per_followup f WHERE f.kind='PAID';
END
$recheck$;
