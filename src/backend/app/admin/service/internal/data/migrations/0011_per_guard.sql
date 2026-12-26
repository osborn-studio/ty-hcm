-- 四组外键、排他和检查约束已按顺序验证既有行。触发器只管新写，另行复核存量。
DO $switch$
BEGIN
 IF EXISTS (SELECT FROM hcm_task t JOIN hcm_revision r
 ON (t.tenant_id,t.book_id,t.revision_id)=(r.tenant_id,r.book_id,r.id)
 JOIN hcm_case c ON (r.tenant_id,r.book_id,r.case_id)=(c.tenant_id,c.book_id,c.id)
 WHERE t.pool_mode AND c.business_code IS DISTINCT FROM 'PER') THEN
  RAISE EXCEPTION '非人事待办不得使用任务池' USING ERRCODE='23514';
 END IF;
 -- 入场前已核整库摘要，只允许从完整兼容键转换。重装不重建目标索引。
 IF EXISTS (SELECT FROM pg_index WHERE indexrelid='ux_per_seat_revision'::regclass
  AND indrelid='hcm_per_seat'::regclass AND indnkeyatts=3 AND indisunique) THEN
  DROP INDEX ux_per_seat_revision;
  CREATE UNIQUE INDEX ux_per_seat_revision ON hcm_per_seat(tenant_id,revision_id,segment_no,slice_no);
 END IF;
END $switch$;
