-- 原政策和占用的新增字段在兼容期未受保护，须在同一事务内先验再换键。
DO $legacy_key$
BEGIN
 -- 入场前已核整库摘要，只允许从完整兼容键转换。重装不重建目标索引。
 IF EXISTS (SELECT FROM pg_index WHERE indexrelid='ux_per_seat_revision'::regclass
  AND indrelid='hcm_per_seat'::regclass AND indnkeyatts=3 AND indisunique) THEN
  -- 兼容阶段没有核准状态机，任何预填的身份、决定或收口都不能充作核准历史。
  IF EXISTS (SELECT FROM hcm_per_policy WHERE state<>'LEGACY' OR version<>1
   OR num_nonnulls(maker_binding_id,checker_binding_id,decision_at,voided_at,closed_by)>0) THEN
   RAISE EXCEPTION '存量政策含未经保护的核准记录' USING ERRCODE='23514',CONSTRAINT='ck_per_legacy_policy';
  END IF;
  -- 旧入口尚未保护前后像、切片和替代清单，禁止在换键时沿用预填的替代号。
  IF EXISTS (SELECT FROM hcm_per_seat WHERE superseded_by IS NOT NULL) THEN
   RAISE EXCEPTION '兼容占用已被提前替代' USING ERRCODE='23514',CONSTRAINT='ck_per_legacy_seat';
  END IF;
  DROP INDEX ux_per_seat_revision;
  CREATE UNIQUE INDEX ux_per_seat_revision ON hcm_per_seat(tenant_id,revision_id,segment_no,slice_no);
 END IF;
END $legacy_key$;
