package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ReadError is a stable failure code for the non-migrating archive reader.
type ReadError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ReadError) Error() string { return e.Message }

// OpenReadOnly opens an existing archive without creating or migrating it.
// Do not use immutable mode: a live importer may have committed rows in the WAL.
func OpenReadOnly(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, &ReadError{"invalid_argument", "archive path is required"}
	}
	if !filepath.IsAbs(path) {
		if filepath.VolumeName(path) != "" || (os.PathSeparator == '\\' && len(path) > 0 && (path[0] == '\\' || path[0] == '/')) {
			return nil, &ReadError{"invalid_argument", "use a fully qualified archive path when specifying a drive or root"}
		}
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		cwd, err = resolveArchivePath(cwd)
		if err != nil {
			return nil, err
		}
		// Preserve parent traversal until symlinks have been followed physically.
		path = cwd + string(os.PathSeparator) + path
	}
	path, err := resolveArchivePath(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &ReadError{"archive_not_found", "archive does not exist; import it explicitly first"}
	}
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &ReadError{"archive_not_found", "archive does not exist; import it explicitly first"}
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, &ReadError{"schema_unsupported", "archive is not a nonempty regular SQLite database"}
	}
	// SQLite may write shared memory even for read-only WAL access.
	// Do not let an existing sidecar redirect those writes to another file.
	shm, err := os.Lstat(path + "-shm")
	if err == nil && !shm.Mode().IsRegular() {
		return nil, &ReadError{"archive_read_failed", "archive shared-memory sidecar is not a regular file"}
	}
	if err == nil {
		single, err := sharedMemoryHasSingleLink(path+"-shm", shm)
		if err != nil {
			return nil, err
		}
		if !single {
			return nil, &ReadError{"archive_read_failed", "archive shared-memory sidecar has multiple links or changed during inspection"}
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	dsn, err := sqliteFileDSN(path)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)", "busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: path}
	if err := s.checkReadSchema(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) checkReadSchema(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "pragma user_version").Scan(&version); err != nil {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && (sqliteErr.Code()&0xff == sqlite3.SQLITE_NOTADB || sqliteErr.Code()&0xff == sqlite3.SQLITE_CORRUPT) {
			return &ReadError{"schema_unsupported", "archive is not a supported SQLite database"}
		}
		return err
	}
	if version > schemaVersion {
		return &ReadError{"schema_unsupported", fmt.Sprintf("archive schema %d is newer than supported schema %d", version, schemaVersion)}
	}
	queries := []string{exactMessageSQL + " limit 0", revisionSQL + " limit 0"}
	if version < schemaVersion {
		// user_version belongs to the application; it cannot identify an archive.
		queries = []string{
			"select source_pk,chat_jid,msg_id,ts,from_me,text,raw_type,starred from messages limit 0",
			"select id,kind,name from chats limit 0",
			"select key,value from sync_state limit 0",
		}
	}
	for _, query := range queries {
		stmt, err := s.db.PrepareContext(ctx, query)
		if err != nil {
			var sqliteErr *sqlite.Error
			if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_ERROR {
				return &ReadError{"schema_unsupported", "file is missing recognizable Telecrawl tables or required columns"}
			}
			return err
		}
		_ = stmt.Close()
	}
	if version < schemaVersion {
		return &ReadError{"migration_required", "archive requires migration by an explicit import before exact reads"}
	}
	if err := s.checkReadIndex(ctx, "messages", "idx_messages_event_id", []string{"event_id"}); err != nil {
		return err
	}
	return s.checkReadIndex(ctx, "message_revisions", "idx_message_revisions_message", []string{"message_event_id", "event_at", "event_id"})
}

func (s *Store) checkReadIndex(ctx context.Context, table, index string, columns []string) error {
	unsupported := &ReadError{"schema_unsupported", "archive is missing a required bounded-read index"}
	var count int
	if err := s.db.QueryRowContext(ctx, `select count(*) from pragma_index_list(?) where name=? and partial=0`, table, index).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return unsupported
	}
	rows, err := s.db.QueryContext(ctx, `select coalesce(name,''),"desc",coll from pragma_index_xinfo(?) where "key"=1 order by seqno`, index)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	i := 0
	for rows.Next() {
		var name, collation string
		var descending int
		if err := rows.Scan(&name, &descending, &collation); err != nil {
			return err
		}
		if i >= len(columns) || name != columns[i] || descending != 0 || collation != "BINARY" {
			return unsupported
		}
		i++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if i != len(columns) {
		return unsupported
	}
	return nil
}

const exactMessageSQL = `select event_id,source_pk,chat_jid,coalesce(chat_name,''),msg_id,coalesce(sender_jid,''),coalesce(sender_name,''),ts,coalesce(edit_ts,0),from_me,coalesce(text,''),raw_type,coalesce(message_type,''),coalesce(media_type,''),coalesce(media_title,''),coalesce(media_path,''),coalesce(media_url,''),coalesce(media_size,0),coalesce(metadata_type,''),coalesce(metadata_title,''),coalesce(metadata_url,''),coalesce(metadata_json,''),starred,coalesce(topic_id,''),coalesce(reply_to_msg_id,''),coalesce(reply_to_chat_jid,''),coalesce(thread_id,''),coalesce(forward_json,''),coalesce(reactions_json,''),coalesce(views,0),coalesce(forwards,0),coalesce(replies_count,0),coalesce(pinned,0),deleted_at,coalesce(deletion_source,''),coalesce(deletion_reason,'') from messages indexed by idx_messages_event_id where event_id COLLATE BINARY=?`

const revisionSQL = `select event_id,message_event_id,event_type,payload_json,event_at,observed_at,coalesce(event_source,''),reason,coalesce(predecessor_event_id,'') from message_revisions indexed by idx_message_revisions_message where message_event_id COLLATE BINARY=?`

const revisionCursorPredicate = " and (event_at, event_id) > (?, ? COLLATE BINARY)"

type ObservedRevision struct {
	MessageRevision
	// Keep the stored ordering key: a zero timestamp displays as Go's zero time.
	EventAtUnix int64 `json:"-"`
}

// ExactRecord reads a message and, optionally, one page of retained observations
// in the same snapshot. The caller owns cursor encoding and presentation.
func (s *Store) ExactRecord(ctx context.Context, eventID string, limit int, afterTime int64, afterID string) (Message, []ObservedRevision, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Message{}, nil, err
	}
	defer rollback(tx)
	rows, err := tx.QueryContext(ctx, exactMessageSQL+" limit 2", eventID)
	if err != nil {
		return Message{}, nil, err
	}
	var message Message
	count := 0
	for rows.Next() {
		message, err = scanSnapshotMessage(rows)
		if err != nil {
			_ = rows.Close()
			return Message{}, nil, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return Message{}, nil, err
	}
	_ = rows.Close()
	if count == 0 {
		return Message{}, nil, &ReadError{"message_not_found", "event ID was not found in this archive"}
	}
	if count != 1 {
		return Message{}, nil, &ReadError{"ambiguous_identity", "event ID identifies multiple archived messages"}
	}
	revisions := make([]ObservedRevision, 0)
	if limit == 0 {
		return message, revisions, nil
	}
	if limit < 1 || limit > 100 {
		return Message{}, nil, &ReadError{"invalid_argument", "limit must be between 1 and 100"}
	}
	query := revisionSQL
	args := []any{eventID}
	if afterID != "" {
		query += revisionCursorPredicate
		args = append(args, afterTime, afterID)
	}
	query += " order by event_at,event_id COLLATE BINARY limit ?"
	args = append(args, limit+1)
	rows, err = tx.QueryContext(ctx, query, args...)
	if err != nil {
		return Message{}, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var revision ObservedRevision
		var eventAt, observedAt int64
		if err := rows.Scan(&revision.EventID, &revision.MessageEventID, &revision.EventType, &revision.PayloadJSON, &eventAt, &observedAt, &revision.EventSource, &revision.Reason, &revision.PredecessorEventID); err != nil {
			return Message{}, nil, err
		}
		revision.EventAt = fromUnix(eventAt)
		revision.EventAtUnix = eventAt
		revision.ObservedAt = fromUnix(observedAt)
		revisions = append(revisions, revision)
	}
	return message, revisions, rows.Err()
}
