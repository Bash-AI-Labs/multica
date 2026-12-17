-- name: DeleteMemoryForIssue :exec
WITH captures AS (
    DELETE FROM memory_capture
    WHERE workspace_id = sqlc.arg('workspace_id')
      AND issue_id = sqlc.arg('issue_id')
    RETURNING id
),
deliveries AS (
    DELETE FROM knowledge_delivery
    WHERE workspace_id = sqlc.arg('workspace_id')
      AND task_id IN (
        SELECT atq.id FROM agent_task_queue AS atq
        WHERE atq.issue_id = sqlc.arg('issue_id')
      )
),
citations AS (
    DELETE FROM knowledge_citation
    WHERE workspace_id = sqlc.arg('workspace_id')
      AND task_id IN (
        SELECT atq.id FROM agent_task_queue AS atq
        WHERE atq.issue_id = sqlc.arg('issue_id')
      )
),
outcomes AS (
    DELETE FROM knowledge_outcome
    WHERE workspace_id = sqlc.arg('workspace_id')
      AND issue_id = sqlc.arg('issue_id')
)
DELETE FROM memory_capture_failure AS mcf
WHERE mcf.workspace_id = sqlc.arg('workspace_id')
  AND mcf.task_id IN (
    SELECT atq.id FROM agent_task_queue AS atq
    WHERE atq.issue_id = sqlc.arg('issue_id')
  );

-- name: FlagMemoryEntriesForDeletedIssue :many
UPDATE knowledge_entry AS ke
SET access_review_required = TRUE,
    access_review_reason = 'source_issue_deleted',
    revision = revision + 1,
    updated_at = now()
WHERE ke.workspace_id = sqlc.arg('workspace_id')
  AND (
    sqlc.arg('issue_id')::uuid = ANY(ke.source_issue_ids)
    OR EXISTS (
      SELECT 1 FROM memory_capture mc
      WHERE mc.workspace_id = sqlc.arg('workspace_id')
        AND mc.issue_id = sqlc.arg('issue_id')
        AND mc.id = ANY(ke.source_capture_ids)
    )
  )
  AND ke.access_review_required = FALSE
RETURNING *;

-- name: DeleteMemoryForWorkspace :exec
WITH captures AS (
    DELETE FROM memory_capture WHERE workspace_id = sqlc.arg('workspace_id')
),
failures AS (
    DELETE FROM memory_capture_failure WHERE workspace_id = sqlc.arg('workspace_id')
),
events AS (
    DELETE FROM knowledge_entry_event WHERE workspace_id = sqlc.arg('workspace_id')
),
deliveries AS (
    DELETE FROM knowledge_delivery WHERE workspace_id = sqlc.arg('workspace_id')
),
citations AS (
    DELETE FROM knowledge_citation WHERE workspace_id = sqlc.arg('workspace_id')
),
outcomes AS (
    DELETE FROM knowledge_outcome WHERE workspace_id = sqlc.arg('workspace_id')
),
retrievals AS (
    DELETE FROM memory_claim_retrieval WHERE workspace_id = sqlc.arg('workspace_id')
),
imports AS (
    DELETE FROM memory_import_checkpoint WHERE workspace_id = sqlc.arg('workspace_id')
),
sweep_state AS (
    DELETE FROM memory_sweep_state WHERE workspace_id = sqlc.arg('workspace_id')
)
DELETE FROM knowledge_entry AS ke WHERE ke.workspace_id = sqlc.arg('workspace_id');

-- name: AnonymizeMemoryActor :exec
WITH captures AS (
    UPDATE memory_capture
    SET closeout_updated_by_id = NULL
    WHERE closeout_updated_by_id = sqlc.arg('actor_id')
),
entries AS (
    UPDATE knowledge_entry
    SET created_by_id = CASE WHEN created_by_id = sqlc.arg('actor_id') THEN NULL ELSE created_by_id END,
        reviewed_by = CASE WHEN reviewed_by = sqlc.arg('actor_id') THEN NULL ELSE reviewed_by END
    WHERE created_by_id = sqlc.arg('actor_id') OR reviewed_by = sqlc.arg('actor_id')
),
events AS (
    UPDATE knowledge_entry_event
    SET actor_id = CASE WHEN actor_id = sqlc.arg('actor_id') THEN NULL ELSE actor_id END,
        snapshot = CASE
          WHEN snapshot->>'created_by_id' = sqlc.arg('actor_id')::uuid::text
            OR snapshot->>'reviewed_by' = sqlc.arg('actor_id')::uuid::text
          THEN jsonb_set(
            jsonb_set(
              snapshot,
              '{created_by_id}',
              CASE WHEN snapshot->>'created_by_id' = sqlc.arg('actor_id')::uuid::text
                THEN 'null'::jsonb ELSE COALESCE(snapshot->'created_by_id','null'::jsonb) END
            ),
            '{reviewed_by}',
            CASE WHEN snapshot->>'reviewed_by' = sqlc.arg('actor_id')::uuid::text
              THEN 'null'::jsonb ELSE COALESCE(snapshot->'reviewed_by','null'::jsonb) END
          )
          ELSE snapshot
        END
    WHERE actor_id = sqlc.arg('actor_id')
       OR snapshot->>'created_by_id' = sqlc.arg('actor_id')::uuid::text
       OR snapshot->>'reviewed_by' = sqlc.arg('actor_id')::uuid::text
),
citations AS (
    UPDATE knowledge_citation SET actor_id = NULL WHERE actor_id = sqlc.arg('actor_id')
),
outcomes AS (
    UPDATE knowledge_outcome SET actor_id = NULL WHERE actor_id = sqlc.arg('actor_id')
)
UPDATE memory_import_checkpoint SET created_by = NULL WHERE created_by = sqlc.arg('actor_id');
