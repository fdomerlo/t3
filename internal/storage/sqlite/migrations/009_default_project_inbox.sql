INSERT INTO sync_tombstones (entity_type, sync_id, deleted_at, device_id)
SELECT 'project', 'CORE', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), ''
WHERE EXISTS (SELECT 1 FROM projects WHERE key = 'CORE')
  AND (
    NOT EXISTS (SELECT 1 FROM projects WHERE key = 'INBOX')
    OR NOT EXISTS (
      SELECT 1 FROM tasks t JOIN projects p ON p.id = t.project_id WHERE p.key = 'CORE'
    )
  )
ON CONFLICT(entity_type, sync_id) DO NOTHING;

UPDATE projects
SET key = 'INBOX',
    name = CASE WHEN name = 'Default' THEN 'Inbox' ELSE name END
WHERE key = 'CORE'
  AND NOT EXISTS (SELECT 1 FROM projects WHERE key = 'INBOX');

DELETE FROM projects
WHERE key = 'CORE'
  AND EXISTS (SELECT 1 FROM projects WHERE key = 'INBOX')
  AND NOT EXISTS (SELECT 1 FROM tasks WHERE project_id = projects.id);

INSERT INTO projects (key, name, created_at)
SELECT 'INBOX', 'Inbox', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
WHERE EXISTS (SELECT 1 FROM projects)
  AND NOT EXISTS (SELECT 1 FROM projects WHERE key = 'INBOX');
