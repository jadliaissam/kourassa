package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// exportTool is a tool that runs an export route and answers a one-time,
// short-lived link to the file (docs/specs/mcp.md "Exports"). The export
// is built synchronously, within MaxExportBytes.
func exportTool(name, title, desc string, in Schema, route string, query func(map[string]any) url.Values) *Tool {
	t := read(name, title, desc, in, output(Schema{
		"uri":        str("The file's link (https): read it with resources/read, or GET it with this connection's bearer token."),
		"filename":   str("The file's name."),
		"mime_type":  str("The file's media type."),
		"size":       Schema{"type": "integer", "description": "Size in bytes."},
		"expires_at": str("When the link stops working (RFC 3339)."),
	}, "uri", "filename", "mime_type", "size", "expires_at"), []string{route}, nil)
	// An export is not idempotent: each call makes a new file (and the
	// export's audit row).
	t.Annotations.IdempotentHint = false
	t.audited, t.link, t.task = true, true, true
	t.run = func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
		ans, err := c.invoke(ctx, route, class(args), query(args), MaxExportBytes)
		if err != nil {
			return nil, "", err
		}
		filename := "export.xlsx"
		if _, ps, err := mime.ParseMediaType(ans.Header.Get("Content-Disposition")); err == nil && ps["filename"] != "" {
			filename = ps["filename"]
		}
		ctype := ans.Header.Get("Content-Type")
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		f, err := c.s.storeFile(ctx, c.P, name, filename, ctype, ans.Body)
		if err != nil {
			return nil, "", err
		}
		return f, "The file " + filename + " is ready: its link works once, for 10 minutes.", nil
	}
	return t
}

// storedFile is an export's link as the tool answers it.
type storedFile struct {
	URI       string    `json:"uri"`
	Filename  string    `json:"filename"`
	MimeType  string    `json:"mime_type"`
	Size      int       `json:"size"`
	ExpiresAt time.Time `json:"expires_at"`
}

// storeFile keeps an export for FileTTL behind a random token, bound to the
// grant; only the token's hash is stored.
func (s *Service) storeFile(ctx context.Context, p oauth.Principal, tool, filename, ctype string, body []byte) (storedFile, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return storedFile{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	var row dbq.CreateMcpFileRow
	err := db.InTx(ctx, s.pool, scope(p), func(tx pgx.Tx) (err error) {
		row, err = dbq.New(tx).CreateMcpFile(ctx, dbq.CreateMcpFileParams{ID: db.NewID(), TokenHash: hash[:], GrantID: p.GrantID,
			AccountID: p.AccountID, OrgID: p.OrgID, Tool: tool, Filename: filename, ContentType: ctype, Body: body,
			TtlS: int32(FileTTL / time.Second)})
		return err
	})
	if err != nil {
		return storedFile{}, err
	}
	return storedFile{URI: s.base + PathFiles + token, Filename: filename, MimeType: ctype, Size: len(body), ExpiresAt: row.ExpiresAt.UTC()}, nil
}

// fileToken is the token of an export link of this server ("" when uri is
// not one).
func (s *Service) fileToken(uri string) string {
	tok, ok := strings.CutPrefix(uri, s.base+PathFiles)
	if !ok || tok == "" || strings.ContainsAny(tok, "/?#") {
		return ""
	}
	return tok
}

// takeFile reads an export once: the grant's own, unexpired, not read yet.
func (s *Service) takeFile(ctx context.Context, p oauth.Principal, token string) (dbq.TakeMcpFileRow, bool, error) {
	hash := sha256.Sum256([]byte(token))
	var f dbq.TakeMcpFileRow
	err := db.InTx(ctx, s.pool, scope(p), func(tx pgx.Tx) (err error) {
		f, err = dbq.New(tx).TakeMcpFile(ctx, dbq.TakeMcpFileParams{TokenHash: hash[:], GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return f, false, nil
	}
	return f, err == nil, err
}

// download serves GET /mcp/files/{token}: the export, once, to the grant
// that made it (its bearer token), within FileTTL.
func (s *Service) download(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Access-Control-Expose-Headers", exposed+", Content-Disposition")
	if !checkOrigin(r) {
		return httpx.Forbidden("origin_not_allowed")
	}
	p, ok, err := s.authenticate(w, r)
	if !ok {
		return err
	}
	f, ok, err := s.takeFile(r.Context(), p, r.PathValue("token"))
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("not_found")
	}
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Filename}))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(f.Body)
	return err
}

// PruneFiles deletes the exports past their life, in bounded batches
// (sweeper task mcp.prune).
func PruneFiles(ctx context.Context, pool *pgxpool.Pool) error {
	for range 20 {
		var n int32
		if err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneMcpFiles(ctx, 2000)
			return err
		}); err != nil {
			return err
		}
		if n < 2000 {
			return nil
		}
	}
	return nil
}
