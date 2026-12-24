SELECT count(CASE WHEN
          (target = 'codex_core::responses_retry' AND feedback_log_body LIKE '%retrying response stream%')
       OR (target = 'codex_core::codex' AND feedback_log_body LIKE '%stream disconnected%retrying%')
       THEN 1 END),
       count(CASE WHEN target = 'codex_core::client' AND feedback_log_body LIKE '%falling back to HTTP%'
       THEN 1 END)
FROM logs
WHERE ts BETWEEN strftime('%s','now') - 900 AND CAST(strftime('%s','now') AS INTEGER)
  AND target IN ('codex_core::responses_retry','codex_core::codex','codex_core::client');
