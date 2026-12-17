package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	DefaultMemoryMaxResults = 3
	DefaultMemoryMaxTokens  = 1200
	DefaultMemoryTimeoutMS  = 800
)

type MemoryDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type MemorySettings struct {
	CaptureEnabled      bool       `json:"capture_enabled"`
	CaptureEnabledAt    *time.Time `json:"capture_enabled_at"`
	RetrievalEnabled    bool       `json:"retrieval_enabled"`
	RetrievalMaxResults int        `json:"retrieval_max_results"`
	RetrievalMaxTokens  int        `json:"retrieval_max_tokens"`
	RetrievalTimeoutMS  int        `json:"retrieval_timeout_ms"`
	RetentionDays       *int       `json:"retention_days"`
	ReviewRoles         []string   `json:"review_roles"`
}

func DefaultMemorySettings() MemorySettings {
	return MemorySettings{
		RetrievalMaxResults: DefaultMemoryMaxResults,
		RetrievalMaxTokens:  DefaultMemoryMaxTokens,
		RetrievalTimeoutMS:  DefaultMemoryTimeoutMS,
		ReviewRoles:         []string{"owner", "admin"},
	}
}

func ParseMemorySettings(raw []byte) MemorySettings {
	settings := DefaultMemorySettings()
	if len(raw) == 0 {
		return settings
	}
	var envelope struct {
		Memory json.RawMessage `json:"memory"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Memory) == 0 {
		return settings
	}
	_ = json.Unmarshal(envelope.Memory, &settings)
	if settings.RetrievalMaxResults <= 0 {
		settings.RetrievalMaxResults = DefaultMemoryMaxResults
	}
	if settings.RetrievalMaxTokens <= 0 {
		settings.RetrievalMaxTokens = DefaultMemoryMaxTokens
	}
	if settings.RetrievalTimeoutMS <= 0 {
		settings.RetrievalTimeoutMS = DefaultMemoryTimeoutMS
	}
	if len(settings.ReviewRoles) == 0 {
		settings.ReviewRoles = []string{"owner", "admin"}
	}
	return settings
}

type MemoryReconcileResult struct {
	Captured       int64 `json:"captured"`
	UsageUpdated   int64 `json:"usage_updated"`
	AccessFlagged  int64 `json:"access_flagged"`
	PayloadsPurged int64 `json:"payloads_purged"`
}

type MemoryService struct {
	DB        MemoryDB
	Now       func() time.Time
	OnChanged func(workspaceID pgtype.UUID, entity, id string)
}

func NewMemoryService(database MemoryDB) *MemoryService {
	return &MemoryService{DB: database, Now: time.Now}
}

func (s *MemoryService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *MemoryService) CurrentTime() time.Time {
	return s.now()
}

func (s *MemoryService) Settings(ctx context.Context, workspaceID pgtype.UUID) (MemorySettings, error) {
	var raw []byte
	if err := s.DB.QueryRow(ctx, `SELECT settings FROM workspace WHERE id=$1`, workspaceID).Scan(&raw); err != nil {
		return MemorySettings{}, err
	}
	return ParseMemorySettings(raw), nil
}

func (s *MemoryService) ReconcileAll(ctx context.Context) (MemoryReconcileResult, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id FROM workspace
		WHERE settings ? 'memory'
		ORDER BY id
	`)
	if err != nil {
		return MemoryReconcileResult{}, err
	}
	defer rows.Close()
	var total MemoryReconcileResult
	var firstErr error
	for rows.Next() {
		var workspaceID pgtype.UUID
		if err := rows.Scan(&workspaceID); err != nil {
			return total, err
		}
		result, err := s.ReconcileWorkspace(ctx, workspaceID, false, nil, nil, pgtype.UUID{})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		total.Captured += result.Captured
		total.UsageUpdated += result.UsageUpdated
		total.AccessFlagged += result.AccessFlagged
		total.PayloadsPurged += result.PayloadsPurged
	}
	if err := rows.Err(); err != nil {
		return total, err
	}
	return total, firstErr
}

// ReconcileWorkspace captures terminal tasks and reconciles late usage. importMode
// intentionally bypasses capture_enabled_at but never capture_enabled itself.
func (s *MemoryService) ReconcileWorkspace(
	ctx context.Context,
	workspaceID pgtype.UUID,
	importMode bool,
	from, to *time.Time,
	projectID pgtype.UUID,
) (MemoryReconcileResult, error) {
	settings, err := s.Settings(ctx, workspaceID)
	if err != nil {
		return MemoryReconcileResult{}, err
	}
	captureAllowed := settings.CaptureEnabled || importMode
	cutoff := time.Unix(0, 0).UTC()
	if settings.CaptureEnabledAt != nil && !importMode {
		cutoff = settings.CaptureEnabledAt.UTC()
	}
	fromValue := cutoff
	if from != nil && from.After(fromValue) {
		fromValue = from.UTC()
	}
	toValue := s.now().Add(time.Nanosecond)
	if to != nil {
		toValue = to.UTC()
	}

	var captured int64
	if captureAllowed {
		err = s.DB.QueryRow(ctx, `
WITH RECURSIVE candidates AS (
    SELECT t.*
    FROM agent_task_queue t
    JOIN agent a ON a.id=t.agent_id
    LEFT JOIN issue i ON i.id=t.issue_id
    WHERE a.workspace_id=$1
      AND t.status IN ('completed','failed','cancelled')
      AND t.completed_at IS NOT NULL
      AND t.completed_at >= $2 AND t.completed_at < $3
      AND ($4::uuid IS NULL OR i.project_id=$4)
      AND NOT EXISTS (
        SELECT 1 FROM memory_capture_failure mcf
        WHERE mcf.workspace_id=$1 AND mcf.task_id=t.id AND mcf.gave_up
      )
), lineage(task_id, ancestor_id, parent_id, depth) AS (
    SELECT c.id, c.id, COALESCE(c.retry_of_task_id, c.rerun_of_task_id, c.parent_task_id), 0
    FROM candidates c
    UNION ALL
    SELECT l.task_id, p.id, COALESCE(p.retry_of_task_id, p.rerun_of_task_id, p.parent_task_id), l.depth+1
    FROM lineage l
    JOIN agent_task_queue p ON p.id=l.parent_id
    WHERE l.depth < 64
), roots AS (
    SELECT DISTINCT ON (task_id) task_id, ancestor_id AS assignment_id
    FROM lineage
    ORDER BY task_id, depth DESC
), usage AS (
    SELECT tu.task_id,
           SUM(tu.input_tokens)::bigint input_tokens,
           SUM(tu.output_tokens)::bigint output_tokens,
           SUM(tu.cache_read_tokens)::bigint cache_read_tokens,
           SUM(tu.cache_write_tokens)::bigint cache_write_tokens,
           SUM(tu.cost_usd_ticks)::bigint cost_usd_ticks,
           SUM(tu.credits_micros)::bigint credits_micros,
           COUNT(*) FILTER (WHERE tu.cost_usd_ticks IS NOT NULL) priced,
           COUNT(*) total,
           MAX(tu.updated_at) usage_synced_at
    FROM task_usage tu JOIN candidates c ON c.id=tu.task_id
    GROUP BY tu.task_id
), inserted AS (
    INSERT INTO memory_capture (
        workspace_id, task_id, issue_id, project_id, agent_id, assignment_id,
        parent_task_id, attempt, resolution_cycle, outcome, failure_reason,
        started_at, finished_at, input_tokens, output_tokens, cache_read_tokens,
        cache_write_tokens, cost_usd_ticks, credits_micros, cost_status,
        usage_synced_at, updated_at
    )
    SELECT $1, c.id, c.issue_id, i.project_id, c.agent_id, r.assignment_id,
           c.parent_task_id, c.attempt,
           1 + COALESCE((
               SELECT COUNT(*)::int FROM activity_log al
               WHERE al.issue_id=c.issue_id AND al.action='status_changed'
                 AND al.created_at < c.created_at
                 AND COALESCE((
                     SELECT ist.category FROM issue_status ist
                     WHERE ist.workspace_id=$1
                       AND ist.key=COALESCE(al.details->>'prev_status', al.details->>'from')
                     LIMIT 1
                 ), COALESCE(al.details->>'prev_status', al.details->>'from')) IN ('done','cancelled')
                 AND COALESCE((
                     SELECT ist.category FROM issue_status ist
                     WHERE ist.workspace_id=$1
                       AND ist.key=COALESCE(al.details->>'status', al.details->>'to')
                     LIMIT 1
                 ), COALESCE(al.details->>'status', al.details->>'to')) NOT IN ('done','cancelled')
           ), 0),
           c.status, NULLIF(COALESCE(c.failure_reason, c.error), ''),
           c.started_at, c.completed_at,
           COALESCE(u.input_tokens,0), COALESCE(u.output_tokens,0),
           COALESCE(u.cache_read_tokens,0), COALESCE(u.cache_write_tokens,0),
           u.cost_usd_ticks, u.credits_micros,
           CASE WHEN COALESCE(u.total,0)=0 THEN 'unavailable'
                WHEN u.priced=u.total THEN 'billed'
                WHEN u.priced>0 THEN 'partial' ELSE 'unavailable' END,
           u.usage_synced_at, $5
    FROM candidates c
    JOIN roots r ON r.task_id=c.id
    LEFT JOIN issue i ON i.id=c.issue_id
    LEFT JOIN usage u ON u.task_id=c.id
    ON CONFLICT (workspace_id, task_id) DO UPDATE SET
        issue_id=EXCLUDED.issue_id, project_id=EXCLUDED.project_id,
        agent_id=EXCLUDED.agent_id, assignment_id=EXCLUDED.assignment_id,
        parent_task_id=EXCLUDED.parent_task_id, attempt=EXCLUDED.attempt,
        resolution_cycle=EXCLUDED.resolution_cycle, outcome=EXCLUDED.outcome,
        failure_reason=EXCLUDED.failure_reason, started_at=EXCLUDED.started_at,
        finished_at=EXCLUDED.finished_at, input_tokens=EXCLUDED.input_tokens,
        output_tokens=EXCLUDED.output_tokens, cache_read_tokens=EXCLUDED.cache_read_tokens,
        cache_write_tokens=EXCLUDED.cache_write_tokens,
        cost_usd_ticks=EXCLUDED.cost_usd_ticks, credits_micros=EXCLUDED.credits_micros,
        cost_status=EXCLUDED.cost_status, usage_synced_at=EXCLUDED.usage_synced_at,
        updated_at=EXCLUDED.updated_at
    RETURNING (xmax=0) AS was_inserted
)
SELECT count(*) FROM inserted WHERE was_inserted
`, workspaceID, fromValue, toValue, nullableUUID(projectID), s.now()).Scan(&captured)
		if err != nil {
			_ = s.recordFailures(ctx, workspaceID, fromValue, toValue, err)
			s.recordSweepState(ctx, workspaceID, err)
			return MemoryReconcileResult{}, fmt.Errorf("capture terminal tasks: %w", err)
		}
	}
	result := MemoryReconcileResult{Captured: captured}

	usageTag, err := s.DB.Exec(ctx, `
WITH usage AS (
    SELECT mc.id,
           SUM(tu.input_tokens)::bigint input_tokens,
           SUM(tu.output_tokens)::bigint output_tokens,
           SUM(tu.cache_read_tokens)::bigint cache_read_tokens,
           SUM(tu.cache_write_tokens)::bigint cache_write_tokens,
           SUM(tu.cost_usd_ticks)::bigint cost_usd_ticks,
           SUM(tu.credits_micros)::bigint credits_micros,
           COUNT(*) FILTER (WHERE tu.cost_usd_ticks IS NOT NULL) priced,
           COUNT(*) total,
           MAX(tu.updated_at) usage_synced_at
    FROM memory_capture mc
    JOIN task_usage tu ON tu.task_id=mc.task_id
    WHERE mc.workspace_id=$1
      AND (mc.usage_synced_at IS NULL OR tu.updated_at > mc.usage_synced_at)
    GROUP BY mc.id
)
UPDATE memory_capture mc SET
    input_tokens=u.input_tokens, output_tokens=u.output_tokens,
    cache_read_tokens=u.cache_read_tokens, cache_write_tokens=u.cache_write_tokens,
    cost_usd_ticks=u.cost_usd_ticks, credits_micros=u.credits_micros,
    cost_status=CASE WHEN u.priced=u.total THEN 'billed'
                     WHEN u.priced>0 THEN 'partial' ELSE 'unavailable' END,
    usage_synced_at=u.usage_synced_at, updated_at=$2
FROM usage u WHERE mc.id=u.id
`, workspaceID, s.now())
	if err != nil {
		s.recordSweepState(ctx, workspaceID, err)
		return result, fmt.Errorf("reconcile usage: %w", err)
	}
	result.UsageUpdated = usageTag.RowsAffected()

	var accessFlagged int64
	err = s.DB.QueryRow(ctx, `
WITH flagged AS (
UPDATE knowledge_entry ke SET
    access_review_required=true,
    access_review_reason='source_inaccessible_or_deleted',
    revision=revision+1,
    updated_at=$2
WHERE ke.workspace_id=$1
  AND NOT ke.access_review_required
  AND (
      EXISTS (SELECT 1 FROM unnest(ke.source_issue_ids) sid
              WHERE NOT EXISTS (SELECT 1 FROM issue i WHERE i.id=sid AND i.workspace_id=$1))
      OR EXISTS (SELECT 1 FROM unnest(ke.source_capture_ids) cid
                 WHERE NOT EXISTS (SELECT 1 FROM memory_capture mc WHERE mc.id=cid AND mc.workspace_id=$1))
      OR EXISTS (
          SELECT 1 FROM unnest(ke.source_capture_ids) cid
          JOIN memory_capture mc ON mc.id=cid AND mc.workspace_id=$1
          LEFT JOIN agent_task_queue source_task ON source_task.id=mc.task_id
          WHERE source_task.id IS NULL
             OR (source_task.chat_session_id IS NOT NULL AND NOT EXISTS (
                 SELECT 1 FROM chat_session source_chat WHERE source_chat.id=source_task.chat_session_id
             ))
             OR (source_task.doc_id IS NOT NULL AND NOT EXISTS (
                 SELECT 1 FROM doc source_doc WHERE source_doc.id=source_task.doc_id AND source_doc.workspace_id=$1
             ))
      )
      OR EXISTS (
          SELECT 1
          FROM unnest(ke.source_issue_ids) sid
          JOIN issue i ON i.id=sid AND i.workspace_id=$1
          JOIN project p ON p.id=i.project_id
          WHERE p.visibility='private' AND ke.project_id IS DISTINCT FROM p.id
      )
      OR EXISTS (
          SELECT 1
          FROM unnest(ke.source_capture_ids) cid
          JOIN memory_capture mc ON mc.id=cid AND mc.workspace_id=$1
          JOIN agent_task_queue source_task ON source_task.id=mc.task_id
          JOIN issue source_issue ON source_issue.id=source_task.issue_id
          JOIN project p ON p.id=source_issue.project_id
          WHERE p.visibility='private' AND ke.project_id IS DISTINCT FROM p.id
      )
      OR EXISTS (
          SELECT 1
          FROM unnest(ke.source_capture_ids) cid
          JOIN memory_capture mc ON mc.id=cid AND mc.workspace_id=$1
          JOIN agent_task_queue source_task ON source_task.id=mc.task_id
          JOIN autopilot_run source_run ON source_run.id=source_task.autopilot_run_id
          JOIN autopilot source_autopilot ON source_autopilot.id=source_run.autopilot_id
          JOIN project p ON p.id=source_autopilot.project_id
          WHERE source_task.issue_id IS NULL
            AND source_task.chat_session_id IS NULL
            AND p.visibility='private'
            AND ke.project_id IS DISTINCT FROM p.id
      )
      OR EXISTS (
          SELECT 1
          FROM unnest(ke.source_capture_ids) cid
          JOIN memory_capture mc ON mc.id=cid AND mc.workspace_id=$1
          JOIN agent_task_queue source_task ON source_task.id=mc.task_id
          JOIN project p ON p.id=(NULLIF(source_task.context->>'project_id',''))::uuid
          WHERE source_task.issue_id IS NULL
            AND source_task.chat_session_id IS NULL
            AND source_task.autopilot_run_id IS NULL
            AND source_task.context->>'type'='quick_create'
            AND p.visibility='private'
            AND ke.project_id IS DISTINCT FROM p.id
      )
      OR EXISTS (
          SELECT 1
          FROM unnest(ke.source_capture_ids) cid
          JOIN memory_capture mc ON mc.id=cid AND mc.workspace_id=$1
          JOIN agent_task_queue source_task ON source_task.id=mc.task_id
          JOIN issue source_parent ON source_parent.id=(NULLIF(source_task.context->>'parent_issue_id',''))::uuid
          JOIN project p ON p.id=source_parent.project_id
          WHERE source_task.issue_id IS NULL
            AND source_task.chat_session_id IS NULL
            AND source_task.autopilot_run_id IS NULL
            AND source_task.context->>'type'='quick_create'
            AND p.visibility='private'
            AND ke.project_id IS DISTINCT FROM p.id
      )
  )
RETURNING ke.*
), audited AS (
INSERT INTO knowledge_entry_event
  (workspace_id,entry_id,revision,action,snapshot,actor_type,reason)
SELECT workspace_id,id,revision,'access_flagged',
       to_jsonb(flagged)-'search_vector','system','source_inaccessible_or_deleted'
FROM flagged
)
SELECT count(*) FROM flagged
`, workspaceID, s.now()).Scan(&accessFlagged)
	if err != nil {
		s.recordSweepState(ctx, workspaceID, err)
		return result, fmt.Errorf("recheck memory sources: %w", err)
	}
	result.AccessFlagged = accessFlagged

	if settings.RetentionDays != nil && *settings.RetentionDays >= 0 {
		retentionTag, retentionErr := s.DB.Exec(ctx, `
			UPDATE memory_capture SET closeout=NULL, human_edited_fields='{}',
				updated_at=$3::timestamptz
			WHERE workspace_id=$1 AND closeout IS NOT NULL
			  AND finished_at < $3::timestamptz - make_interval(days => $2::int)
		`, workspaceID, *settings.RetentionDays, s.now())
		if retentionErr != nil {
			s.recordSweepState(ctx, workspaceID, retentionErr)
			return result, fmt.Errorf("apply memory retention: %w", retentionErr)
		}
		result.PayloadsPurged = retentionTag.RowsAffected()
	}
	_, _ = s.DB.Exec(ctx, `
		DELETE FROM memory_capture_failure mcf
		WHERE mcf.workspace_id=$1
		  AND EXISTS (
		    SELECT 1 FROM memory_capture mc
		    WHERE mc.workspace_id=mcf.workspace_id AND mc.task_id=mcf.task_id
		  )
	`, workspaceID)
	s.recordSweepState(ctx, workspaceID, nil)
	if s.OnChanged != nil && (result.Captured > 0 || result.UsageUpdated > 0 || result.PayloadsPurged > 0) {
		s.OnChanged(workspaceID, "capture", "")
	}
	if s.OnChanged != nil && result.AccessFlagged > 0 {
		s.OnChanged(workspaceID, "entry", "")
	}
	return result, nil
}

func nullableUUID(value pgtype.UUID) any {
	if !value.Valid {
		return nil
	}
	return value
}

func (s *MemoryService) recordFailures(ctx context.Context, workspaceID pgtype.UUID, from, to time.Time, cause error) error {
	_, err := s.DB.Exec(ctx, `
INSERT INTO memory_capture_failure (workspace_id, task_id, attempts, last_error, last_attempt_at, gave_up)
SELECT $1, t.id, 1, left($4, 4000), $5, false
FROM agent_task_queue t JOIN agent a ON a.id=t.agent_id
WHERE a.workspace_id=$1 AND t.status IN ('completed','failed','cancelled')
  AND t.completed_at >= $2 AND t.completed_at < $3
  AND NOT EXISTS (SELECT 1 FROM memory_capture mc WHERE mc.workspace_id=$1 AND mc.task_id=t.id)
ON CONFLICT (workspace_id, task_id) DO UPDATE SET
 attempts=memory_capture_failure.attempts+1,
 last_error=EXCLUDED.last_error, last_attempt_at=EXCLUDED.last_attempt_at,
 gave_up=memory_capture_failure.attempts+1 >= 5
`, workspaceID, from, to, cause.Error(), s.now())
	return err
}

func (s *MemoryService) recordSweepState(ctx context.Context, workspaceID pgtype.UUID, cause error) {
	errorText := ""
	if cause != nil {
		errorText = cause.Error()
	}
	_, _ = s.DB.Exec(ctx, `
		INSERT INTO memory_sweep_state(workspace_id,last_sweep_at,last_error)
		VALUES ($1,$2,NULLIF($3,''))
		ON CONFLICT (workspace_id) DO UPDATE SET
		  last_sweep_at=EXCLUDED.last_sweep_at,last_error=EXCLUDED.last_error
	`, workspaceID, s.now(), errorText)
}
