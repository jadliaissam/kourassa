package files

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

// KindDeleteObject is the job that removes a deleted file's object from the
// bucket (Round 102). It is queued in the transaction that deletes the file
// row, so the object goes exactly when the row does; the worker retries a
// failed delete (a missing object is no error).
const KindDeleteObject = "files.delete_object"

// DeleteObjectPayload is the job's payload: the object key only.
type DeleteObjectPayload struct {
	Key string `json:"key"`
}

// DeleteObjectHandler removes the job's object from store, unless a files
// row still names it (M10-T04b, migration 00111: a professor who copied from
// a shared course holds their own row for the owner's object). The check runs
// under the object's advisory lock, which a copy takes before it adds such a
// row, and the delete happens before that lock is released: a copy waiting
// on it then sees the source row gone.
func DeleteObjectHandler(store Store, pool *pgxpool.Pool) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p DeleteObjectPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil || p.Key == "" || strings.Contains(p.Key, "..") {
			return jobs.Permanent(errors.New("files: delete_object: bad payload"))
		}
		if store == nil {
			return errors.New("files: delete_object: no storage configured")
		}
		// A media upload's key (MediaUploadKey) also takes the checked copy
		// CheckMedia may have written at the file's own key before a set that
		// then failed or was refused: the row still named the upload key, so
		// nothing else would ever delete that copy. Each key goes only once
		// no row names it (an adopted row names the copy, which then stays).
		keys := []string{p.Key}
		if own, ok := strings.CutSuffix(p.Key, mediaUploadSuffix); ok && own != "" {
			keys = append(keys, own)
		}
		return db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			if err := q.LockFileObjects(ctx, keys); err != nil {
				return err
			}
			for _, k := range keys {
				used, err := q.FileObjectInUse(ctx, k)
				if err != nil {
					return err
				}
				if used {
					continue
				}
				if err := store.Delete(ctx, k); err != nil {
					return err
				}
			}
			return nil
		})
	}
}
