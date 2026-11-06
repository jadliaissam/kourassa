package files

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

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

// DeleteObjectHandler removes the job's object from store.
func DeleteObjectHandler(store Store) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p DeleteObjectPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil || p.Key == "" || strings.Contains(p.Key, "..") {
			return jobs.Permanent(errors.New("files: delete_object: bad payload"))
		}
		if store == nil {
			return errors.New("files: delete_object: no storage configured")
		}
		return store.Delete(ctx, p.Key)
	}
}
