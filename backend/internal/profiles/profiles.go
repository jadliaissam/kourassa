// Package profiles serves a student's profile and institutional identity
// (M1-T07a): name, phone and photo; an Apogee/CNE ID; an institutional
// email verified by a code, which is never a login identifier (Round 40).
// Changing an ID that roster matching confirmed (M1-T09) opens a review for
// the professor instead of overwriting it. Spec: docs/specs/profiles.md.
package profiles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

const (
	// CodeTTL is how long an institutional email code works.
	CodeTTL = 30 * time.Minute
	// ResendCooldown is the code throttle (ROADMAP 2.9: 1/min).
	ResendCooldown = time.Minute
	// maxAttempts wrong codes spend a code; dailyAttempts caps them per day
	// across codes.
	maxAttempts   = 5
	dailyAttempts = 20
	// dailyCodes caps the codes sent per student per day: the address is the
	// student's choice, so the org's sender must not become a mail cannon.
	dailyCodes = 10
)

var (
	idPattern    = regexp.MustCompile(`^[A-Z0-9]{1,32}$`)
	phonePattern = regexp.MustCompile(`^\+?[0-9 ().-]{6,20}$`)
)

// Service serves the profile routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service
	now   func() time.Time
}

// New returns a Service; fs checks uploaded photos (nil: photos refused).
func New(pool *pgxpool.Pool, fs *files.Service) *Service {
	return &Service{pool: pool, files: fs, now: time.Now}
}

// Routes registers the student's profile routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/me/profile", authz.Student, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/me/profile", authz.Student, s.run(authz.Update, s.setContact))
	reg.Handle("PUT /app/me/photo", authz.Student, s.setPhoto)
	reg.Handle("DELETE /app/me/photo", authz.Student, s.run(authz.Update, s.removePhoto))
	reg.Handle("PUT /app/me/institutional-id", authz.Student, s.run(authz.Update, s.setID))
	reg.Handle("POST /app/me/institutional-email", authz.Student, s.run(authz.Update, s.addEmail))
	reg.Handle("POST /app/me/institutional-email/verify", authz.Student, s.verifyEmail)
	reg.Handle("DELETE /app/me/institutional-email", authz.Student, s.run(authz.Update, s.removeEmail))
	reg.Handle("DELETE /app/me/institutional-email/pending", authz.Student, s.run(authz.Update, s.cancelEmail))
}

// Review is the student's open request to change a confirmed ID.
type Review struct {
	// NewInstitutionalID is nil when the student asks to remove the ID.
	NewInstitutionalID *string   `json:"new_institutional_id"`
	CreatedAt          time.Time `json:"created_at"`
}

// Profile is what the Me tab shows.
type Profile struct {
	// DisplayName is the Latin-script name, DisplayNameAr the Arabic-script
	// one (nil when unset). NameReview: the Latin field holds Arabic letters
	// (a name from before both fields), so the page asks for the Latin name.
	DisplayName   string  `json:"display_name"`
	DisplayNameAr *string `json:"display_name_ar"`
	// The name parts (NM-T01s), null when unset (an older account: the web
	// proposes a split of the full names for the student to confirm).
	FirstName                *string    `json:"first_name"`
	LastName                 *string    `json:"last_name"`
	FirstNameAr              *string    `json:"first_name_ar"`
	LastNameAr               *string    `json:"last_name_ar"`
	NameReview               bool       `json:"name_review"`
	Email                    string     `json:"email"`
	Phone                    *string    `json:"phone"`
	PhotoFileID              *uuid.UUID `json:"photo_file_id"`
	InstitutionalID          *string    `json:"institutional_id"`
	InstitutionalIDConfirmed bool       `json:"institutional_id_confirmed"`
	// InstitutionalEmail is set once verified; PendingEmail awaits its code.
	InstitutionalEmail *string `json:"institutional_email"`
	PendingEmail       *string `json:"pending_email"`
	Review             *Review `json:"review"`
	// Timezone is the IANA zone of the student's org (M7-T09): the web shows
	// the student's own dates (devices, notifications) in it.
	Timezone string `json:"timezone"`
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// storedOf are the profile's names as stored; readers drop the parts that no
// longer compose their full name (names.Stored.Checked).
func storedOf(p dbq.GetStudentProfileRow) names.Stored {
	return names.Stored{Latin: p.DisplayName, Arabic: p.DisplayNameAr, First: p.FirstName, Last: p.LastName,
		FirstAr: p.FirstNameAr, LastAr: p.LastNameAr}
}

func load(ctx context.Context, q *dbq.Queries, a auth.Actor) (Profile, error) {
	p, err := q.GetStudentProfile(ctx, dbq.GetStudentProfileParams{AccountID: a.AccountID, OrgID: &a.ActiveOrgID})
	if err != nil {
		return Profile{}, err
	}
	n := storedOf(p).Checked()
	out := Profile{DisplayName: p.DisplayName, DisplayNameAr: p.DisplayNameAr, FirstName: n.First, LastName: n.Last,
		FirstNameAr: n.FirstAr, LastNameAr: n.LastAr, NameReview: names.HasArabicLetter(p.DisplayName), Email: p.Email, Phone: p.Phone, PhotoFileID: p.PhotoFileID,
		InstitutionalID: p.InstitutionalID, InstitutionalIDConfirmed: p.InstitutionalIDConfirmedAt != nil,
		InstitutionalEmail: p.InstitutionalEmail, Timezone: p.OrgTimezone}
	if p.PendingEmail != "" {
		out.PendingEmail = &p.PendingEmail
	}
	if p.ReviewID != nil {
		out.Review = &Review{NewInstitutionalID: p.ReviewNewID, CreatedAt: *p.ReviewCreatedAt}
	}
	return out, nil
}

func reply(w http.ResponseWriter, ctx context.Context, q *dbq.Queries, a auth.Actor, status int) error {
	p, err := load(ctx, q, a)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]Profile{"profile": p})
}

// get answers GET /app/me/profile: 200 {profile}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	return reply(w, r.Context(), dbq.New(tx), a, http.StatusOK)
}

// setContact answers PUT /app/me/profile {first_name?, last_name?,
// first_name_ar?, last_name_ar?, phone} or, from an older client,
// {display_name, display_name_ar?, phone}: 200 {profile}; 400 the part codes
// (invalid_first_name, first_name_not_latin, ...) or invalid_name,
// name_not_latin, invalid_name_ar, name_ar_not_arabic (package names),
// invalid_phone. With parts, a pair none of whose keys is sent is kept, the
// Latin pair needs both, the Arabic pair is both or neither ("" or null for
// both clears it); the full names are composed from them. display_name is checked
// only when it differs from the stored one, so an older name (Arabic letters
// in the Latin field) does not block a phone change. display_name_ar absent
// keeps the stored one; "" or null clears it. An empty phone removes it. The
// audit names the changed fields, never their values.
func (s *Service) setContact(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		DisplayName string `json:"display_name"`
		// Raw, to tell an absent field (kept) from "" or null (cleared).
		DisplayNameAr json.RawMessage `json:"display_name_ar"`
		Phone         string          `json:"phone"`
		names.Parts
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	before, err := q.GetStudentProfile(ctx, dbq.GetStudentProfileParams{AccountID: a.AccountID, OrgID: &a.ActiveOrgID})
	if err != nil {
		return err
	}
	nb := storedOf(before)
	after, nerr := names.Save(in.Parts, in.DisplayName, in.DisplayNameAr, nb)
	if nerr != nil {
		return nerr
	}
	var phone *string
	if p := strings.TrimSpace(in.Phone); p != "" {
		if !phonePattern.MatchString(p) {
			return httpx.BadRequest("invalid_phone", "a phone number is 6 to 20 digits, spaces, dashes or dots, with an optional leading +")
		}
		phone = &p
	}
	if _, err := q.SetStudentContact(ctx, dbq.SetStudentContactParams{DisplayName: after.Latin, DisplayNameAr: after.Arabic, Phone: phone,
		FirstName: after.First, LastName: after.Last, FirstNameAr: after.FirstAr, LastNameAr: after.LastAr, ID: a.AccountID, OrgID: &a.ActiveOrgID}); err != nil {
		return err
	}
	changed := names.Changed(nb, after)
	if !sameID(before.Phone, phone) {
		changed = append(changed, "phone")
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "student.profile_updated", "account", a.AccountID, map[string]any{"fields": changed}); err != nil {
		return err
	}
	return reply(w, ctx, q, a, http.StatusOK)
}

// setPhoto answers PUT /app/me/photo {file_id}: a profile_photo the student
// uploaded (400 invalid_file_id) and that is in the bucket (409
// upload_missing / upload_mismatch). Takes a reference, releases the old
// photo's. 200 {profile}.
func (s *Service) setPhoto(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}
	var in struct {
		FileID uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	var f dbq.File
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		var err error
		f, err = dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: in.FileID, OrgID: &org})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeProfilePhoto || f.OwnerID != a.AccountID)) {
			return httpx.BadRequest("invalid_file_id", "file_id is not a photo you uploaded")
		}
		return err
	})
	if err != nil {
		return err
	}
	// Outside the transactions: a round trip to the bucket.
	if err := s.files.CheckUploaded(ctx, f); err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		before, err := q.GetStudentPhotoForUpdate(ctx, dbq.GetStudentPhotoForUpdateParams{ID: a.AccountID, OrgID: &org})
		if err != nil {
			return err
		}
		if before == nil || *before != f.ID {
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: &org}); err != nil {
				return err
			}
			if err := addRef(ctx, q, f.ID, org, 1); err != nil {
				return err
			}
			if before != nil {
				if err := addRef(ctx, q, *before, org, -1); err != nil {
					return err
				}
			}
			if err := q.SetStudentPhoto(ctx, dbq.SetStudentPhotoParams{PhotoFileID: &f.ID, ID: a.AccountID, OrgID: &org}); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, org, "student.photo_set", "account", a.AccountID, map[string]any{"file_id": f.ID}); err != nil {
				return err
			}
		}
		return reply(w, ctx, q, a, http.StatusOK)
	})
}

// removePhoto answers DELETE /app/me/photo: idempotent; 200 {profile}.
func (s *Service) removePhoto(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	org := a.ActiveOrgID
	before, err := q.GetStudentPhotoForUpdate(ctx, dbq.GetStudentPhotoForUpdateParams{ID: a.AccountID, OrgID: &org})
	if err != nil {
		return err
	}
	if before != nil {
		if err := addRef(ctx, q, *before, org, -1); err != nil {
			return err
		}
		if err := q.SetStudentPhoto(ctx, dbq.SetStudentPhotoParams{ID: a.AccountID, OrgID: &org}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.photo_removed", "account", a.AccountID, nil); err != nil {
			return err
		}
	}
	return reply(w, ctx, q, a, http.StatusOK)
}

func addRef(ctx context.Context, q *dbq.Queries, file, org uuid.UUID, delta int32) error {
	n, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: file, OrgID: &org, Delta: delta})
	if err == nil && n != 1 {
		err = fmt.Errorf("profiles: file %s of org %s: reference not updated", file, org)
	}
	return err
}

// NormalizeID returns an Apogee/CNE ID as stored: spaces dropped, upper case;
// "" for none. ok is false for anything else than 1 to 32 letters and digits.
func NormalizeID(s string) (id string, ok bool) {
	id = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	return id, id == "" || idPattern.MatchString(id)
}

// setID answers PUT /app/me/institutional-id {institutional_id} ("" removes
// it): 200 {profile}; 400 invalid_institutional_id. While the ID is
// unconfirmed it is simply saved; once confirmed (M1-T09) a different value
// opens a review (profile.review) and the confirmed one stays, and the
// confirmed value again withdraws the review.
func (s *Service) setID(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		InstitutionalID string `json:"institutional_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	norm, ok := NormalizeID(in.InstitutionalID)
	if !ok {
		return httpx.BadRequest("invalid_institutional_id", "an ID is 1 to 32 letters and digits")
	}
	var id *string
	if norm != "" {
		id = &norm
	}
	ctx := r.Context()
	q := dbq.New(tx)
	org := a.ActiveOrgID
	p, err := lockProfile(ctx, q, a)
	if err != nil {
		return err
	}
	switch {
	case p.InstitutionalIDConfirmedAt == nil:
		if !sameID(p.InstitutionalID, id) {
			if err := q.SetInstitutionalID(ctx, dbq.SetInstitutionalIDParams{InstitutionalID: id, AccountID: a.AccountID, OrgID: org}); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, org, "student.institutional_id_set", "account", a.AccountID, map[string]any{"removed": id == nil}); err != nil {
				return err
			}
		}
	case sameID(p.InstitutionalID, id):
		n, err := q.WithdrawIdentityReview(ctx, dbq.WithdrawIdentityReviewParams{AccountID: &a.AccountID, OrgID: org})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := audit.Org(ctx, q, a, org, "student.identity_review_withdrawn", "account", a.AccountID, nil); err != nil {
				return err
			}
		}
	default:
		open, err := q.OpenIdentityReview(ctx, dbq.OpenIdentityReviewParams{AccountID: a.AccountID, OrgID: org})
		if err == nil && sameID(open, id) {
			break // the same request again: nothing changes
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rv, err := q.UpsertIdentityReview(ctx, dbq.UpsertIdentityReviewParams{ID: db.NewID(), OrgID: org, AccountID: a.AccountID,
			OldInstitutionalID: *p.InstitutionalID, NewInstitutionalID: id})
		if err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.identity_review_requested", "account", a.AccountID, map[string]any{"review": rv.ID}); err != nil {
			return err
		}
	}
	return reply(w, ctx, q, a, http.StatusOK)
}

func sameID(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func lockProfile(ctx context.Context, q *dbq.Queries, a auth.Actor) (dbq.StudentProfile, error) {
	if err := q.EnsureStudentProfile(ctx, dbq.EnsureStudentProfileParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID}); err != nil {
		return dbq.StudentProfile{}, err
	}
	return q.LockStudentProfile(ctx, dbq.LockStudentProfileParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID})
}

func codeHash(account uuid.UUID, email, code string) []byte {
	h := sha256.Sum256([]byte(account.String() + ":" + email + ":" + code))
	return h[:]
}

// addEmail answers POST /app/me/institutional-email {email}: sends a code to
// the address (the old codes stop working), at most one per ResendCooldown
// (429 with Retry-After). 202 {profile} with pending_email; 400
// invalid_email; 429 codes_exhausted after 10 codes in a day. The verified
// address, if any, stays until the new one is confirmed.
func (s *Service) addEmail(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	email, err := mailer.ParseRecipient(strings.ToLower(strings.TrimSpace(in.Email)))
	if err != nil {
		return httpx.BadRequest("invalid_email", "a valid email address is required")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	org := a.ActiveOrgID
	if _, err := lockProfile(ctx, q, a); err != nil { // one sender at a time
		return err
	}
	recent, err := q.RecentInstitutionalEmailCode(ctx, dbq.RecentInstitutionalEmailCodeParams{AccountID: a.AccountID, OrgID: org, Since: s.now().Add(-ResendCooldown)})
	if err != nil {
		return err
	}
	if recent {
		w.Header().Set("Retry-After", strconv.Itoa(int(ResendCooldown/time.Second)))
		return httpx.TooManyRequests()
	}
	sent, err := q.InstitutionalEmailCodesSince(ctx, dbq.InstitutionalEmailCodesSinceParams{AccountID: a.AccountID, OrgID: org, Since: s.now().Add(-24 * time.Hour)})
	if err != nil {
		return err
	}
	if sent >= dailyCodes {
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "codes_exhausted", Message: "too many codes today: try again tomorrow"}
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	if err := q.SpendInstitutionalEmailCodes(ctx, dbq.SpendInstitutionalEmailCodesParams{AccountID: a.AccountID, OrgID: org}); err != nil {
		return err
	}
	if err := q.CreateInstitutionalEmailCode(ctx, dbq.CreateInstitutionalEmailCodeParams{ID: db.NewID(), OrgID: org, AccountID: a.AccountID,
		Email: email, CodeHash: codeHash(a.AccountID, email, code), ExpiresAt: s.now().Add(CodeTTL)}); err != nil {
		return err
	}
	acct, err := q.GetAccount(ctx, a.AccountID)
	if err != nil {
		return err
	}
	if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "institutional_email", To: email, Locale: acct.Locale,
		Data: map[string]string{"code": code, "minutes": strconv.Itoa(int(CodeTTL / time.Minute))}}); err != nil {
		return err
	}
	return reply(w, ctx, q, a, http.StatusAccepted)
}

// verifyEmail answers POST /app/me/institutional-email/verify {code}: the
// pending address becomes the verified institutional email. 200 {profile};
// 400 wrong_code (counts an attempt; 5 spend the code); 410 verify_expired
// (no pending code); 429 verify_locked (20 wrong codes a day); 409
// institutional_email_taken (another student of the org verified it).
func (s *Service) verifyEmail(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	code := strings.Join(strings.Fields(in.Code), "")
	ctx := r.Context()
	org := a.ActiveOrgID
	wrong := false
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// The profile first, as addEmail does: one lock order, no deadlock
		// between a verify and a resend from two tabs; it also serializes the
		// daily count below.
		if _, err := lockProfile(ctx, q, a); err != nil {
			return err
		}
		tries, err := q.InstitutionalEmailAttemptsSince(ctx, dbq.InstitutionalEmailAttemptsSinceParams{AccountID: a.AccountID, OrgID: org, Since: s.now().Add(-24 * time.Hour)})
		if err != nil {
			return err
		}
		if tries >= dailyAttempts {
			return &httpx.Error{Status: http.StatusTooManyRequests, Code: "verify_locked", Message: "too many wrong codes today: try again tomorrow"}
		}
		v, err := q.OpenInstitutionalEmailCodeForUpdate(ctx, dbq.OpenInstitutionalEmailCodeForUpdateParams{AccountID: a.AccountID, OrgID: org, Now: s.now()})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && v.Attempts >= maxAttempts) {
			return &httpx.Error{Status: http.StatusGone, Code: "verify_expired", Message: "this code no longer works: ask for a new one"}
		} else if err != nil {
			return err
		}
		if len(code) != 6 || subtle.ConstantTimeCompare(codeHash(a.AccountID, v.Email, code), v.CodeHash) != 1 {
			// Committed: the attempt counts even though the answer is an error.
			wrong = true
			return q.CountInstitutionalEmailAttempt(ctx, dbq.CountInstitutionalEmailAttemptParams{ID: v.ID, OrgID: org})
		}
		now := s.now()
		if err := q.SetInstitutionalEmail(ctx, dbq.SetInstitutionalEmailParams{InstitutionalEmail: &v.Email, VerifiedAt: &now, AccountID: a.AccountID, OrgID: org}); err != nil {
			if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return httpx.Conflict("institutional_email_taken", "another student of this institution already uses this address")
			}
			return err
		}
		if err := q.SpendInstitutionalEmailCodes(ctx, dbq.SpendInstitutionalEmailCodesParams{AccountID: a.AccountID, OrgID: org}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.institutional_email_verified", "account", a.AccountID, nil); err != nil {
			return err
		}
		return reply(w, ctx, q, a, http.StatusOK)
	})
	if err != nil {
		return err
	}
	if wrong {
		return httpx.BadRequest("wrong_code", "this is not the code we sent")
	}
	return nil
}

// cancelEmail answers DELETE /app/me/institutional-email/pending: the codes
// sent stop working; a verified address stays. Idempotent; 200 {profile}.
func (s *Service) cancelEmail(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	if err := q.SpendInstitutionalEmailCodes(ctx, dbq.SpendInstitutionalEmailCodesParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID}); err != nil {
		return err
	}
	return reply(w, ctx, q, a, http.StatusOK)
}

// removeEmail answers DELETE /app/me/institutional-email: drops the verified
// address and any pending code; idempotent. 200 {profile}.
func (s *Service) removeEmail(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	org := a.ActiveOrgID
	p, err := lockProfile(ctx, q, a)
	if err != nil {
		return err
	}
	if err := q.SpendInstitutionalEmailCodes(ctx, dbq.SpendInstitutionalEmailCodesParams{AccountID: a.AccountID, OrgID: org}); err != nil {
		return err
	}
	if p.InstitutionalEmail != nil {
		if err := q.SetInstitutionalEmail(ctx, dbq.SetInstitutionalEmailParams{AccountID: a.AccountID, OrgID: org}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.institutional_email_removed", "account", a.AccountID, nil); err != nil {
			return err
		}
	}
	return reply(w, ctx, q, a, http.StatusOK)
}
