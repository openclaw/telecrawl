package cli

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/openclaw/telecrawl/internal/localfile"
	"github.com/openclaw/telecrawl/internal/store"
)

type exactEnvelope struct {
	Version int              `json:"version"`
	OK      bool             `json:"ok"`
	Data    any              `json:"data,omitempty"`
	Error   *store.ReadError `json:"error,omitempty"`
}

type exactCursor struct {
	Version int    `json:"v"`
	EventID string `json:"message"`
	Time    int64  `json:"time"`
	LastID  string `json:"last"`
}

type exactPage[T any] struct {
	EventID    string `json:"event_id"`
	Items      []T    `json:"items"`
	Truncated  bool   `json:"truncated"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type exactMedia struct {
	Type       string `json:"type,omitempty"`
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	Size       int64  `json:"size,omitempty"`
	LocalState string `json:"local_state"`
	LocalPath  string `json:"local_path,omitempty"`
}

func (r *runtime) runExact(kind string, args []string) error {
	data, err := r.exactData(kind, args)
	if err == nil {
		return r.print(exactEnvelope{Version: 1, OK: true, Data: data})
	}
	var readErr *store.ReadError
	if !errors.As(err, &readErr) {
		readErr = &store.ReadError{Code: "archive_read_failed", Message: "could not read the selected archive"}
		if ExitCode(err) == 2 {
			readErr = &store.ReadError{Code: "invalid_argument", Message: err.Error()}
		}
	}
	if r.json {
		if printErr := r.print(exactEnvelope{Version: 1, Error: readErr}); printErr != nil {
			return printErr
		}
	}
	code := 1
	if readErr.Code == "invalid_argument" {
		code = 2
	}
	return &cliError{code: code, err: readErr}
}

func (r *runtime) exactData(kind string, args []string) (any, error) {
	fs := flag.NewFlagSet("telecrawl "+kind, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	eventID := fs.String("event-id", "", "")
	limit := 20
	cursorText := ""
	if kind != "message" {
		fs.IntVar(&limit, "limit", 20, "")
		fs.StringVar(&cursorText, "cursor", "", "")
	}
	if err := parseFlagsOnly(fs, args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(*eventID) == "" || limit < 1 || limit > 100 {
		return nil, &store.ReadError{Code: "invalid_argument", Message: "--event-id is required; --limit must be between 1 and 100"}
	}
	var cursor exactCursor
	if cursorText != "" {
		if len(cursorText) > 4096 {
			return nil, &store.ReadError{Code: "invalid_argument", Message: "invalid cursor for this event and command"}
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursorText)
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.Version != 1 || cursor.EventID != *eventID || cursor.LastID == "" || kind != "revisions" {
			return nil, &store.ReadError{Code: "invalid_argument", Message: "invalid cursor for this event and command"}
		}
	}
	st, err := store.OpenReadOnly(r.ctx, r.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	revisionLimit := 0
	if kind == "revisions" {
		revisionLimit = limit
	}
	message, revisions, err := st.ExactRecord(r.ctx, *eventID, revisionLimit, cursor.Time, cursor.LastID)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "message":
		// Paths have a separate confined metadata interface; never echo raw paths.
		message.MediaPath = ""
		return struct {
			Message store.Message `json:"message"`
			Deleted bool          `json:"deleted"`
		}{message, !message.DeletedAt.IsZero()}, nil
	case "revisions":
		page := exactPage[store.ObservedRevision]{EventID: *eventID, Items: revisions, Truncated: len(revisions) > limit}
		if page.Truncated {
			page.Items = revisions[:limit]
			last := page.Items[limit-1]
			raw, err := json.Marshal(exactCursor{Version: 1, EventID: *eventID, Time: last.EventAtUnix, LastID: last.EventID})
			if err != nil {
				return nil, err
			}
			page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
		}
		return page, nil
	default:
		page := exactPage[exactMedia]{EventID: *eventID, Items: make([]exactMedia, 0)}
		if message.MediaType != "" || message.MediaPath != "" || message.MediaURL != "" || message.MediaTitle != "" || message.MediaSize != 0 {
			state, path := localMediaReference(filepath.Join(filepath.Dir(st.Path()), "media"), message.MediaPath,
				filepath.Join(filepath.Dir(r.dbPath), "media"))
			page.Items = append(page.Items, exactMedia{Type: message.MediaType, Title: message.MediaTitle, URL: message.MediaURL, Size: message.MediaSize, LocalState: state, LocalPath: path})
		}
		return page, nil
	}
}

func localMediaReference(root, path string, aliases ...string) (string, string) {
	if path == "" {
		return "not_retained", ""
	}
	if !filepath.IsAbs(path) {
		// Discard the unused import prefix before checking traversal. An import
		// can legitimately use ../archive.db, but only this fixed suffix is read.
		parts := strings.Split(filepath.ToSlash(path), "/")
		if len(parts) >= 3 {
			digest := parts[len(parts)-1]
			if len(digest) == 64 && parts[len(parts)-3] == "media" && parts[len(parts)-2] == digest[:2] {
				if _, err := hex.DecodeString(digest); err == nil {
					path = filepath.Join(parts[len(parts)-2], digest)
				}
			}
		}
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return "rejected", ""
		}
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "unavailable", ""
	}
	selectedRoot := root
	parent, err := filepath.EvalSymlinks(filepath.Dir(root))
	if errors.Is(err, os.ErrNotExist) {
		return "missing", ""
	}
	if err != nil {
		return "unavailable", ""
	}
	root = filepath.Join(parent, filepath.Base(root))
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	} else if localfile.Within(selectedRoot, path) {
		// Resolve only the selected parent alias, never symlinks within media.
		rel, err := filepath.Rel(selectedRoot, path)
		if err != nil {
			return "rejected", ""
		}
		path = filepath.Join(root, rel)
	}
	if filepath.IsAbs(path) && !localfile.Within(root, path) {
		rootInfo, rootErr := os.Lstat(root)
		for _, alias := range aliases {
			alias, err = filepath.Abs(alias)
			if err != nil || !localfile.Within(alias, path) {
				continue
			}
			aliasInfo, aliasErr := os.Lstat(alias)
			// Only rebase an operator-selected alias of this exact media directory.
			if rootErr != nil || aliasErr != nil || !rootInfo.IsDir() || !aliasInfo.IsDir() || !os.SameFile(rootInfo, aliasInfo) {
				continue
			}
			rel, err := filepath.Rel(alias, path)
			if err == nil {
				path = filepath.Join(root, rel)
				break
			}
		}
	}
	if !localfile.Within(root, path) || filepath.Clean(path) != path || path == root {
		return "rejected", ""
	}
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", ""
	}
	if err != nil {
		return "unavailable", ""
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "rejected", ""
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "unavailable", ""
	}
	defer func() { _ = r.Close() }()
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "rejected", ""
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for i := range parts {
		info, err = r.Lstat(filepath.Join(parts[:i+1]...))
		if errors.Is(err, os.ErrNotExist) {
			return "missing", ""
		}
		if err != nil {
			return "unavailable", ""
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return "rejected", ""
		}
	}
	return "available", path
}
