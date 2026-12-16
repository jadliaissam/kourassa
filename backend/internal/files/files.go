// Package files is the files service: uploads and downloads go straight
// between the browser and the bucket (Cloudflare R2; MinIO in development)
// with presigned URLs, and the API signs them after its checks. Size and
// type are signed into the upload, so the storage enforces them. See
// docs/specs/files.md.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Owner kinds (files.owner_kind).
const (
	OwnerOrg       = "org"
	OwnerProfessor = "professor"
)

// Purposes. Each consumer task adds its own, with who may upload and read.
const (
	// PurposeOrgLogo is an org's logo, set by the platform admin in the org
	// settings and shown to the org's members.
	PurposeOrgLogo = "org_logo"
	// PurposeRoster is a class roster (CSV or XLSX) a professor uploads in
	// the active org for the API to parse (M1-T08). Only the uploader reads it:
	// it lists students' names and IDs.
	PurposeRoster = "roster"
	// PurposeFeedbackScreenshot is the optional screenshot of a professor's
	// feedback (M1-T24), in the active org. The uploader and the platform
	// admin (who reads feedback) read it.
	PurposeFeedbackScreenshot = "feedback_screenshot"
	// PurposeProfilePhoto is a student's profile photo (M1-T07a), resized in
	// the browser first; readable by the student and the org's professors.
	PurposeProfilePhoto = "profile_photo"
	// PurposeJustification is a student's absence justification (M1-T21):
	// a certificate, often health data. Readable by the student who uploaded
	// it and the professor who owns the class it was submitted to, nobody
	// else (not the org's other professors, not the platform admin).
	PurposeJustification = "justification"
	// PurposeCourseFile is a professor's course file (M2-T04): a file item
	// or an image in a page. Professor-owned (no org); readable by the
	// owner and by the active members of a class of a course that uses it
	// (course_files).
	PurposeCourseFile = "course_file"
	// PurposeLabFile is a lab's material or an exercise given as a file
	// (M4-T01b): a professor's upload in the active org, any type and size
	// the org allows. Its uploader reads it; the class's students read it
	// through a lab they see (M4-T02a), closed ones included.
	PurposeLabFile = "lab_file"
	// PurposeLabSubmission is a file a student sends with a lab answer
	// (M4-T02b, owner: any type, under 10 MB): read by the student and by
	// the professor who owns the class (LabSubmissionFileReader).
	PurposeLabSubmission = "lab_submission"
	// PurposeAssignmentSubmission is a file a student sends with an
	// assignment (M5-T02a; the lab answer's rules: any type, under 10 MB):
	// read by the student and by the professor who owns the class
	// (AssignmentFileReader).
	PurposeAssignmentSubmission = "assignment_submission"
	// PurposeProjectReport is a file a student attaches to a project report
	// submission (M12-T04a; any type, under 10 MB): read by the project's
	// supervisor and linked students through the project report download routes.
	PurposeProjectReport = "project_report"
	// PurposePhdReport is a file a PhD student attaches to a yearly progress
	// report (M13-T03a; PDF or DOCX, under 10 MB): read by the uploader, and
	// by the PhD record's supervisor and co-supervisors through the PhD
	// report download routes only.
	PurposePhdReport = "phd_report"
	// PurposeChatAttachment is a file sent with a chat message (M8-T03a,
	// M8 decision 7): uploaded by an account that may send in the chat
	// channel named at upload (channel_id), org-owned, the org's types and
	// at most ChatAttachmentMaxBytes. Readable only through a live message
	// that carries it, by whoever may read that message's channel
	// (ChatFileChannel, then ChatChannel); nobody else, the uploader
	// included (the composer previews its local copy). Its uploaded_at
	// means "sent": only the chat send's TakeChatFile sets it (never
	// MarkFileUploaded), so a file is sent once.
	PurposeChatAttachment = "chat_attachment"
	// PurposePresentationResource is a file attached to a student
	// presentation (PR-T01s): uploaded by an assigned student or the
	// class's professor, the org's types and size limit. Read by its
	// uploader here; the presentation's professor and assigned students
	// read it through the presentation routes (internal/presentations).
	PurposePresentationResource = "presentation_resource"
	// PurposeWrittenExamCopy is a scan of a student's copy of a written
	// exam (WE-T01): a phone photo or a file the class's professor uploads,
	// WrittenExamCopyTypes, at most WrittenExamCopyMaxBytes. Read by its
	// uploader here; the student reads her own through the written exam
	// routes once the exam is published (internal/writtenexams).
	PurposeWrittenExamCopy = "written_exam_copy"
	// PurposeRosterPhoto is a photo of a printed class list a professor
	// uploads for the AI to read (internal/ai, roster.go): RosterPhotoTypes,
	// at most RosterPhotoMaxBytes. Read by its uploader here and by the AI
	// worker; nothing points to it, so the unreferenced cleanup deletes it
	// after UnreferencedGrace.
	PurposeRosterPhoto = "roster_photo"
)

// RosterPhotoMaxBytes caps a photo of a class list (the web sends a
// downscaled JPEG of a few hundred KB; a phone's original fits too).
const RosterPhotoMaxBytes = 10 << 20

// RosterPhotoTypes are the extensions a photo of a class list may have:
// the image types the three AI providers read.
var RosterPhotoTypes = []string{"png", "jpg", "jpeg", "webp"}

// WrittenExamCopyMaxBytes caps a scan of a copy (a phone photo of a page, or
// a scanned PDF of the whole copy).
const WrittenExamCopyMaxBytes = 20 << 20

// WrittenExamCopyTypes are the extensions a scan of a copy may have.
var WrittenExamCopyTypes = []string{"pdf", "png", "jpg", "jpeg", "webp"}

// ChatAttachmentMaxBytes caps a chat attachment (M8 decision 7: the org's
// limit, at most 10 MiB).
const ChatAttachmentMaxBytes = 10 << 20

// LabSubmissionMaxBytes caps a file sent with a lab answer (owner, Round 104).
const LabSubmissionMaxBytes = 10 << 20

// ImageMaxBytes caps an image inserted in a page (M2-T04).
const ImageMaxBytes = 10 << 20

const (
	// LogoMaxBytes caps a logo (an org's, a course's, a class's) whatever
	// the org's limit (2 MiB before MD-T01s).
	LogoMaxBytes = 512 << 10
	// uploadTTL is how long a signed upload stays usable.
	uploadTTL = 15 * time.Minute
	// downloadTTL is how long a signed download URL works; the redirect to it
	// may be cached for downloadCache.
	downloadTTL   = 5 * time.Minute
	downloadCache = time.Minute
	maxNameLen    = 255
)

// PhotoMaxBytes caps a profile photo whatever the org's limit: the browser
// sends a 512 px image of a few dozen KB.
const PhotoMaxBytes = 1 << 20

// RosterMaxBytes caps a roster file whatever the org's limit: a class list
// of a few hundred rows is tens of kilobytes.
const RosterMaxBytes = 2 << 20

// ScreenshotMaxBytes caps a feedback screenshot whatever the org's limit.
const ScreenshotMaxBytes = 5 << 20

// JustificationMaxBytes caps a justification (a phone photo or a PDF).
const JustificationMaxBytes = 5 << 20

// JustificationTypes are the extensions a justification may have.
var JustificationTypes = []string{"pdf", "png", "jpg", "jpeg", "webp"}

// PhdReportTypes are the extensions a PhD yearly report attachment may have.
var PhdReportTypes = []string{"pdf", "docx"}

// RosterTypes are the extensions a roster may have.
var RosterTypes = []string{"csv", "xlsx"}

// LogoTypes are the extensions a logo may have: raster images browsers show
// everywhere (no SVG: it can carry script).
var LogoTypes = []string{"png", "jpg", "jpeg", "webp"}

// contentTypes maps an extension to the Content-Type signed into its upload.
// It does not decide what is allowed (the limits do); an extension missing
// here is stored as application/octet-stream.
var contentTypes = map[string]string{
	"pdf":  "application/pdf",
	"doc":  "application/msword",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xls":  "application/vnd.ms-excel",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"ppt":  "application/vnd.ms-powerpoint",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet",
	"odp":  "application/vnd.oasis.opendocument.presentation",
	"rtf":  "application/rtf",
	"txt":  "text/plain",
	"csv":  "text/csv",
	"md":   "text/markdown",
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"zip":  "application/zip",
	"7z":   "application/x-7z-compressed",
	"rar":  "application/vnd.rar",
	"tar":  "application/x-tar",
	"gz":   "application/gzip",
}

// ContentType returns the Content-Type an extension is stored with.
func ContentType(ext string) string {
	if ct, ok := contentTypes[ext]; ok {
		return ct
	}
	return "application/octet-stream"
}

// inline lists the types a browser may show in place; everything else is
// downloaded (Content-Disposition: attachment).
var inline = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf"}

// Limits are the per-file size cap and the allowed extensions.
type Limits struct {
	MaxBytes int64
	Types    []string
	// AnyType lifts the type list (a lab answer's file, owner: any type;
	// an unknown type is stored as application/octet-stream and always
	// downloaded, never shown in place).
	AnyType bool
}

// ErrNotConfigured is the answer of every file route while S3_* is unset
// (production before the R2 bucket exists).
var ErrNotConfigured = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "files_not_configured", Message: "file storage is not configured"}

// ErrOrgArchived refuses a new logo for an archived org, like a new invite
// (restore the org first); removing the current logo is still allowed.
var ErrOrgArchived = httpx.Conflict("org_archived", "restore the org before changing its logo")

// Service serves /app/files and the admin usage view on the request pool.
type Service struct {
	pool     *pgxpool.Pool
	store    Store // nil: not configured
	defaults Limits
	// now is the clock of a chat mute's expiry (UX3-T04s); tests set it.
	now func() time.Time
}

// New returns the service. store nil means file storage is not configured:
// the routes answer 503 files_not_configured. defaults are the env limits
// (UPLOAD_MAX_BYTES, UPLOAD_TYPES).
func New(pool *pgxpool.Pool, store Store, defaults Limits) *Service {
	return &Service{pool: pool, store: store, defaults: defaults, now: time.Now}
}

// SetClock replaces the clock (tests): the end of a chat mute is read with it.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Store is the file storage (nil: not configured), for a service that
// removes files (the student purge, M1-T23b).
func (s *Service) Store() Store { return s.store }

// Routes registers the file routes. Who may upload or read a file depends on
// its purpose and owner, so the routes are open to any signed-in account and
// each handler authorizes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/files", authz.Self, s.HandleCreate)
	reg.Handle("GET /app/files/{id}", authz.Self, s.HandleDownload)
	reg.Handle("GET /app/admin/files/usage", authz.Platform, s.HandleUsage)
}

// View is a file as the API returns it. URL is the download route.
type View struct {
	ID        uuid.UUID `json:"id"`
	Purpose   string    `json:"purpose"`
	Name      string    `json:"name"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// ViewOf returns the API view of f.
func ViewOf(f dbq.File) View {
	return View{ID: f.ID, Purpose: f.Purpose, Name: f.Name, Mime: f.Mime, Size: f.Size, URL: "/app/files/" + f.ID.String(), CreatedAt: f.CreatedAt}
}

// Signed is a recorded file with the presigned PUT that uploads it.
type Signed struct {
	File   View      `json:"file"`
	Upload Presigned `json:"upload"`
}

// SignCourseFile records a course file of owner and signs its upload, in
// tx (the caller's, in the professor's scope): the env limits, or an image
// (raster types, ImageMaxBytes) when image is set. Errors: invalid_name,
// type_not_allowed, file_too_large, files_not_configured.
func (s *Service) SignCourseFile(ctx context.Context, q *dbq.Queries, owner uuid.UUID, name string, size int64, image bool) (Signed, error) {
	if s.store == nil {
		return Signed{}, ErrNotConfigured
	}
	name, ext, err := cleanName(name)
	if err != nil {
		return Signed{}, err
	}
	if size < 1 {
		return Signed{}, httpx.BadRequest("invalid_size", "size must be a positive number of bytes")
	}
	l := s.defaults
	if image {
		l = Limits{MaxBytes: min(l.MaxBytes, ImageMaxBytes), Types: LogoTypes}
	}
	if err := l.check(ext, size); err != nil {
		return Signed{}, err
	}
	id := db.NewID()
	f, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: id, OwnerKind: OwnerProfessor, OwnerID: owner, Purpose: PurposeCourseFile,
		ObjectKey: "professors/" + owner.String() + "/" + id.String(), Name: name, Mime: ContentType(ext), Size: size})
	if err != nil {
		return Signed{}, err
	}
	return Signed{File: ViewOf(f), Upload: s.store.PresignPut(f.ObjectKey, f.Size, f.Mime, uploadTTL)}, nil
}

// OrgLimits returns the limits for an org's files: its overrides, or the env
// defaults.
func (s *Service) OrgLimits(o dbq.Org) Limits {
	l := s.defaults
	if o.UploadMaxBytes != nil {
		l.MaxBytes = *o.UploadMaxBytes
	}
	if o.UploadTypes != nil {
		l.Types = o.UploadTypes
	}
	return l
}

// ChatAttachmentLimits are a chat attachment's limits in org o (M8-T03a):
// the org's types, its size limit capped at ChatAttachmentMaxBytes. The
// upload checks them; the chat's channel list tells them to the composer
// (M8-T03b).
func (s *Service) ChatAttachmentLimits(o dbq.Org) Limits {
	l := s.OrgLimits(o)
	l.MaxBytes = min(l.MaxBytes, ChatAttachmentMaxBytes)
	return l
}

// check validates an upload of size bytes named with extension ext.
func (l Limits) check(ext string, size int64) error {
	if !l.AnyType && !slices.Contains(l.Types, ext) {
		return httpx.BadRequest("type_not_allowed", "allowed file types: "+strings.Join(l.Types, ", "))
	}
	if size > l.MaxBytes {
		return httpx.BadRequest("file_too_large", "the file is larger than "+strconv.FormatInt(l.MaxBytes, 10)+" bytes")
	}
	return nil
}

// cleanName returns the file name to store (path parts dropped, trimmed)
// and its lowercased extension.
func cleanName(name string) (string, string, error) {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxNameLen || strings.ContainsFunc(name, unicode.IsControl) {
		return "", "", httpx.BadRequest("invalid_name", "name is required, at most 255 characters")
	}
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return name, "", nil
	}
	return name, strings.ToLower(name[dot+1:]), nil
}

type createRequest struct {
	Purpose string     `json:"purpose"`
	OrgID   *uuid.UUID `json:"org_id"`
	// ChannelID is the chat channel a chat attachment is for (required for
	// that purpose only).
	ChannelID *uuid.UUID `json:"channel_id"`
	Name      string     `json:"name"`
	Size      int64      `json:"size"`
}

type createResponse struct {
	File   View      `json:"file"`
	Upload Presigned `json:"upload"`
}

func actor(r *http.Request) auth.Actor {
	a, _ := auth.ActorFrom(r.Context())
	return a
}

// HandleCreate answers POST /app/files {purpose, org_id?, name, size}: after
// the purpose's checks it records the file and returns 201 {file, upload},
// where upload is the presigned PUT the browser sends the bytes with. The
// file is usable once a consumer route (the org logo) has checked it in the
// bucket.
func (s *Service) HandleCreate(w http.ResponseWriter, r *http.Request) error {
	if s.store == nil {
		return ErrNotConfigured
	}
	var in createRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	name, ext, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if in.Size < 1 {
		return httpx.BadRequest("invalid_size", "size must be a positive number of bytes")
	}
	a := actor(r)
	var f dbq.File
	switch in.Purpose {
	case PurposeOrgLogo, PurposeOrgBanner:
		if in.OrgID == nil {
			return httpx.BadRequest("invalid_org_id", "org_id is required for an org logo or banner")
		}
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Create); err != nil {
			return err
		}
		org := *in.OrgID
		scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin}
		err = db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			o, err := q.GetOrg(r.Context(), org)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("not_found")
			} else if err != nil {
				return err
			}
			if o.ArchivedAt != nil {
				return ErrOrgArchived
			}
			slot, _ := mediaSlot(in.Purpose)
			if err := mediaLimits(s.OrgLimits(o), slot).check(ext, in.Size); err != nil {
				return err
			}
			id := db.NewID()
			f, err = q.CreateFile(r.Context(), dbq.CreateFileParams{
				ID: id, OwnerKind: OwnerOrg, OrgID: &org, OwnerID: a.AccountID, Purpose: in.Purpose,
				ObjectKey: MediaUploadKey(OrgObjectKey(org, id)), Name: name, Mime: ContentType(ext), Size: in.Size,
			})
			return err
		})
	case PurposeRoster, PurposeFeedbackScreenshot, PurposeProfilePhoto, PurposeJustification, PurposeLabFile, PurposeLabSubmission, PurposeAssignmentSubmission, PurposeProjectReport, PurposePhdReport, PurposePresentationResource, PurposeWrittenExamCopy, PurposeRosterPhoto:
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
			return err
		}
		// A photo and a justification are a student's (M1-T07a, M1-T21);
		// rosters and screenshots are professors'.
		studentFile := in.Purpose == PurposeProfilePhoto || in.Purpose == PurposeJustification || in.Purpose == PurposeLabSubmission || in.Purpose == PurposeAssignmentSubmission || in.Purpose == PurposeProjectReport || in.Purpose == PurposePhdReport
		// A presentation's resource is either's (PR-T01s).
		if (in.Purpose != PurposePresentationResource && studentFile != (a.Kind == db.RoleStudent)) || (a.Kind != db.RoleStudent && a.Kind != db.RoleProfessor) {
			return httpx.Forbidden(authz.CodeForbidden)
		}
		if in.OrgID != nil && *in.OrgID != a.ActiveOrgID {
			return httpx.BadRequest("invalid_org_id", "this file belongs to the active org")
		}
		purpose, maxBytes, types := PurposeRoster, int64(RosterMaxBytes), RosterTypes
		switch in.Purpose {
		case PurposeFeedbackScreenshot:
			purpose, maxBytes, types = PurposeFeedbackScreenshot, ScreenshotMaxBytes, LogoTypes
		case PurposeProfilePhoto:
			purpose, maxBytes, types = PurposeProfilePhoto, PhotoMaxBytes, LogoTypes
		case PurposeJustification:
			purpose, maxBytes, types = PurposeJustification, JustificationMaxBytes, JustificationTypes
		case PurposeLabFile:
			// The org's own limits (UPLOAD_MAX_BYTES, UPLOAD_TYPES).
			purpose, maxBytes, types = PurposeLabFile, math.MaxInt64, nil
		case PurposeLabSubmission:
			purpose, maxBytes, types = PurposeLabSubmission, LabSubmissionMaxBytes, nil
		case PurposeAssignmentSubmission:
			purpose, maxBytes, types = PurposeAssignmentSubmission, LabSubmissionMaxBytes, nil
		case PurposeProjectReport:
			purpose, maxBytes, types = PurposeProjectReport, LabSubmissionMaxBytes, nil
		case PurposePhdReport:
			purpose, maxBytes, types = PurposePhdReport, LabSubmissionMaxBytes, PhdReportTypes
		case PurposePresentationResource:
			// The org's own limits (UPLOAD_MAX_BYTES, UPLOAD_TYPES).
			purpose, maxBytes, types = PurposePresentationResource, math.MaxInt64, nil
		case PurposeWrittenExamCopy:
			purpose, maxBytes, types = PurposeWrittenExamCopy, WrittenExamCopyMaxBytes, WrittenExamCopyTypes
		case PurposeRosterPhoto:
			purpose, maxBytes, types = PurposeRosterPhoto, RosterPhotoMaxBytes, RosterPhotoTypes
		}
		org := a.ActiveOrgID
		err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			o, err := q.GetOrg(r.Context(), org)
			if err != nil {
				return err
			}
			l := s.OrgLimits(o)
			l.MaxBytes = min(l.MaxBytes, maxBytes)
			if types != nil {
				l.Types = types
			}
			l.AnyType = purpose == PurposeLabSubmission || purpose == PurposeAssignmentSubmission || purpose == PurposeProjectReport
			if err := l.check(ext, in.Size); err != nil {
				return err
			}
			id := db.NewID()
			f, err = q.CreateFile(r.Context(), dbq.CreateFileParams{
				ID: id, OwnerKind: OwnerOrg, OrgID: &org, OwnerID: a.AccountID, Purpose: purpose,
				ObjectKey: "orgs/" + org.String() + "/" + id.String(), Name: name, Mime: ContentType(ext), Size: in.Size,
			})
			return err
		})
	case PurposeChatAttachment:
		f, err = s.createChatAttachment(r, a, in, name, ext)
	default:
		return httpx.BadRequest("invalid_purpose", "unknown purpose")
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, createResponse{File: ViewOf(f), Upload: s.store.PresignPut(f.ObjectKey, f.Size, f.Mime, uploadTTL)})
}

// createChatAttachment records a chat attachment (M8-T03a) of a in the
// active org, for channel_id: the caller must be able to send there now,
// with the rules of a send (docs/specs/chat.md): the channel readable by
// them (else 404 not_found), its switch on (403 chat_disabled, the owner
// too), the class not read-only (409 class_read_only). Impersonation and
// the platform admin are refused by authz (a write in an org). Size: the
// org's limit, at most ChatAttachmentMaxBytes; types: the org's. The file
// is not tied to the channel: the send checks its own channel.
func (s *Service) createChatAttachment(r *http.Request, a auth.Actor, in createRequest, name, ext string) (dbq.File, error) {
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return dbq.File{}, err
	}
	if a.Kind != db.RoleStudent && a.Kind != db.RoleProfessor {
		return dbq.File{}, httpx.Forbidden(authz.CodeForbidden)
	}
	if in.OrgID != nil && *in.OrgID != a.ActiveOrgID {
		return dbq.File{}, httpx.BadRequest("invalid_org_id", "this file belongs to the active org")
	}
	if in.ChannelID == nil {
		return dbq.File{}, httpx.BadRequest("invalid_channel_id", "channel_id is required for a chat attachment")
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	var f dbq.File
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		ch, err := q.ChatChannel(ctx, dbq.ChatChannelParams{ID: *in.ChannelID, OrgID: org, AccountID: a.AccountID, Now: s.now()})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if !ch.Enabled {
			return httpx.Forbidden("chat_disabled")
		}
		// classes.ReadOnlyReason's order (classes imports files).
		switch {
		case ch.ClassArchivedAt != nil:
			return errClassReadOnly("class_archived")
		case ch.OrgArchivedAt != nil:
			return errClassReadOnly("org_archived")
		case ch.OwnerStatus != "active":
			return errClassReadOnly("owner_inactive")
		}
		// A muted student cannot post in the class channel (M8-T04a;
		// chat.ErrMuted, chat imports files).
		if ch.Muted {
			return httpx.Forbidden("chat_muted")
		}
		o, err := q.GetOrg(ctx, org)
		if err != nil {
			return err
		}
		if err := s.ChatAttachmentLimits(o).check(ext, in.Size); err != nil {
			return err
		}
		id := db.NewID()
		f, err = q.CreateFile(ctx, dbq.CreateFileParams{
			ID: id, OwnerKind: OwnerOrg, OrgID: &org, OwnerID: a.AccountID, Purpose: PurposeChatAttachment,
			ObjectKey: "orgs/" + org.String() + "/" + id.String(), Name: name, Mime: ContentType(ext), Size: in.Size,
		})
		return err
	})
	return f, err
}

// errClassReadOnly is classes.ErrReadOnly (classes imports files).
func errClassReadOnly(reason string) error {
	return httpx.Conflict("class_read_only", "this class is read-only ("+reason+")")
}

// authorizeRead decides whether a may download f, from the row's own org or
// owner (authz.Authorize: 404 for another tenant's file).
func authorizeRead(a auth.Actor, f dbq.File) error {
	switch {
	case f.OwnerKind == OwnerOrg && f.OrgID != nil:
		// An org logo or banner is org settings, which the platform admin
		// manages.
		if (f.Purpose == PurposeOrgLogo || f.Purpose == PurposeOrgBanner) && a.Kind == db.RolePlatformAdmin {
			return authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read)
		}
		// A roster (or a photo of one) lists students: its uploader only (an impersonation of
		// them reads it too). A lab file too: students read it through a
		// lab they see (LabFileStudentReader, in HandleDownload).
		// A chat attachment is read only through its message (chatReader
		// in HandleDownload), never by ownership.
		if f.Purpose == PurposeChatAttachment {
			return httpx.NotFound("not_found")
		}
		if (f.Purpose == PurposeRoster || f.Purpose == PurposeLabFile || f.Purpose == PurposeLabSubmission || f.Purpose == PurposeAssignmentSubmission || f.Purpose == PurposeProjectReport || f.Purpose == PurposePhdReport || f.Purpose == PurposePresentationResource || f.Purpose == PurposeWrittenExamCopy || f.Purpose == PurposeRosterPhoto) && f.OwnerID != a.AccountID {
			return httpx.NotFound("not_found")
		}
		// A feedback screenshot: its uploader, and the platform admin who
		// reads the feedback (M1-T24).
		if f.Purpose == PurposeFeedbackScreenshot {
			if a.Kind == db.RolePlatformAdmin {
				return authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read)
			}
			if f.OwnerID != a.AccountID {
				return httpx.NotFound("not_found")
			}
		}
		// A student's photo: the student, and the org's professors (not
		// classmates), while it is the student's photo (a removed or replaced
		// one has no reference left).
		if f.Purpose == PurposeProfilePhoto && f.OwnerID != a.AccountID && (a.Kind != db.RoleProfessor || f.RefCount == 0) {
			return httpx.NotFound("not_found")
		}
		return authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: *f.OrgID}, authz.Read)
	case f.OwnerKind == OwnerProfessor:
		return authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: f.OwnerID}, authz.Read)
	}
	return httpx.NotFound("not_found")
}

// disposition is the Content-Disposition of a download: images and PDFs
// inline, anything else as an attachment, with the stored name (an ASCII
// fallback plus the UTF-8 form, RFC 6266).
func disposition(f dbq.File) string {
	kind := "attachment"
	if slices.Contains(inline, f.Mime) {
		kind = "inline"
	}
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, f.Name)
	return kind + `; filename="` + ascii + `"; filename*=UTF-8''` + uriEncode(f.Name, true)
}

// HandleDownload answers GET /app/files/{id} with a 302 to a presigned GET
// that expires after downloadTTL. A file that is not the caller's, or not
// uploaded yet, is 404.
func (s *Service) HandleDownload(w http.ResponseWriter, r *http.Request) error {
	if s.store == nil {
		return ErrNotConfigured
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	a := actor(r)
	var f dbq.File
	classOwner, labReader, chatReader, courseReader := false, false, false, false
	var student *dbq.CourseFileForStudentRow
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if f, err = q.GetFile(r.Context(), id); err != nil {
			// A course file is the professor's (RLS hides it from a
			// student): a member of a class of the course reads it
			// through the function (M2-T04).
			if errors.Is(err, pgx.ErrNoRows) && a.Kind == db.RoleStudent {
				row, ferr := q.CourseFileForStudent(r.Context(), dbq.CourseFileForStudentParams{FileID: id, AccountID: a.AccountID, OrgID: a.ActiveOrgID})
				if ferr == nil {
					student = &row
					return nil
				}
				if !errors.Is(ferr, pgx.ErrNoRows) {
					return ferr // a failure, not a refusal
				}
			}
			return err
		}
		// A course file: also a professor a course using it is shared with
		// (M10-T04a, any role; RLS shows them the row for the same reason).
		if f.Purpose == PurposeCourseFile && f.OwnerKind == OwnerProfessor && f.OwnerID != a.AccountID && a.Kind == db.RoleProfessor {
			if courseReader, err = q.SharedCourseFileReader(r.Context(), f.ID); err != nil {
				return err
			}
		}
		// A justification: also the professor who owns its class.
		if f.Purpose == PurposeJustification && f.OwnerID != a.AccountID && a.Kind == db.RoleProfessor && f.OrgID != nil {
			classOwner, err = q.JustificationFileReader(r.Context(), dbq.JustificationFileReaderParams{FileID: &f.ID, OrgID: *f.OrgID, AccountID: a.AccountID})
		}
		// A lab answer's file: also the professor who owns its class (M4-T02b).
		if f.Purpose == PurposeLabSubmission && f.OwnerID != a.AccountID && a.Kind == db.RoleProfessor && f.OrgID != nil {
			labReader, err = q.LabSubmissionFileReader(r.Context(), dbq.LabSubmissionFileReaderParams{FileID: f.ID, OrgID: *f.OrgID, AccountID: a.AccountID})
			if err != nil {
				return err
			}
		}
		// An assignment's file: also the professor who owns its class (M5-T02a).
		if f.Purpose == PurposeAssignmentSubmission && f.OwnerID != a.AccountID && a.Kind == db.RoleProfessor && f.OrgID != nil {
			labReader, err = q.AssignmentFileReader(r.Context(), dbq.AssignmentFileReaderParams{FileID: f.ID, OrgID: *f.OrgID, AccountID: a.AccountID})
			if err != nil {
				return err
			}
		}
		// A lab file: also the students of a lab that shows it (M4-T02a).
		if f.Purpose == PurposeLabFile && a.Kind == db.RoleStudent && f.OrgID != nil {
			labReader, err = q.LabFileStudentReader(r.Context(), dbq.LabFileStudentReaderParams{FileID: f.ID, OrgID: *f.OrgID, AccountID: a.AccountID})
		}
		// A chat attachment (M8-T03a): whoever may read the channel of the
		// live message that carries it, as the messages' read decides
		// (ChatChannel: a class channel's owner and active students, a
		// DM's owner and its active member; a student not while the
		// channel's switch is off). In the active org only.
		if f.Purpose == PurposeChatAttachment && f.OrgID != nil && *f.OrgID == a.ActiveOrgID {
			chatReader, err = s.chatReader(r.Context(), q, a, f)
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if student != nil {
		w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(downloadCache/time.Second)))
		http.Redirect(w, r, s.store.PresignGet(student.ObjectKey, downloadTTL, disposition(dbq.File{Name: student.Name, Mime: student.Mime})), http.StatusFound)
		return nil
	}
	if f.Purpose == PurposeJustification && f.OwnerID != a.AccountID && !classOwner {
		return httpx.NotFound("not_found")
	}
	if chatReader {
		// The channel's read was checked; the org's read still applies
		// (the platform admin has no academic content).
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: *f.OrgID}, authz.Read); err != nil {
			return err
		}
	} else if !labReader && !courseReader {
		if err := authorizeRead(a, f); err != nil {
			return err
		}
	}
	return s.RedirectDownload(w, r, f)
}

// RedirectDownload answers with a 302 to a presigned GET URL for f.
func (s *Service) RedirectDownload(w http.ResponseWriter, r *http.Request, f dbq.File) error {
	if s.store == nil {
		return ErrNotConfigured
	}
	if f.UploadedAt == nil {
		return httpx.NotFound("not_found")
	}
	w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(downloadCache/time.Second)))
	http.Redirect(w, r, s.store.PresignGet(f.ObjectKey, downloadTTL, disposition(f)), http.StatusFound)
	return nil
}

// chatReader says whether a may read chat attachment f: through the live
// message that carries it, in a channel a may read now.
func (s *Service) chatReader(ctx context.Context, q *dbq.Queries, a auth.Actor, f dbq.File) (bool, error) {
	ch, err := q.ChatFileChannel(ctx, dbq.ChatFileChannelParams{FileID: &f.ID, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	c, err := q.ChatChannel(ctx, dbq.ChatChannelParams{ID: ch, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return c.IsOwner || c.Enabled, nil
}

// CheckUploaded makes sure f's object is in the bucket with the signed size
// and type. (A chat_attachment's uploaded_at means "sent": only the chat
// send's TakeChatFile sets it, so it is looked up in the bucket until then.) Consumers call it before taking the first reference to a file
// (outside their transaction: it is a network round trip); an already
// checked file is not looked up again.
func (s *Service) CheckUploaded(ctx context.Context, f dbq.File) error {
	if f.UploadedAt != nil {
		return nil
	}
	if s.store == nil {
		return ErrNotConfigured
	}
	obj, err := s.store.Stat(ctx, f.ObjectKey)
	if errors.Is(err, ErrNotFound) {
		return httpx.Conflict("upload_missing", "the file has not been uploaded")
	} else if err != nil {
		return err
	}
	mt, _, _ := mime.ParseMediaType(obj.ContentType)
	if obj.Size != f.Size || mt != f.Mime {
		// Cannot happen through a signed upload; refuse rather than trust it.
		return httpx.Conflict("upload_mismatch", "the stored file does not match the upload")
	}
	return nil
}

// Open checks f in the bucket (CheckUploaded) and streams it, cut at its
// signed size: a consumer that parses a file on the server (a roster) reads
// at most that many bytes.
func (s *Service) Open(ctx context.Context, f dbq.File) (io.ReadCloser, error) {
	if err := s.CheckUploaded(ctx, f); err != nil {
		return nil, err
	}
	rc, err := s.store.Open(ctx, f.ObjectKey)
	if errors.Is(err, ErrNotFound) {
		return nil, httpx.Conflict("upload_missing", "the file has not been uploaded")
	} else if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(rc, f.Size), rc}, nil
}

// Usage is the storage taken by one org or one professor (uploaded files).
type Usage struct {
	OrgID     *uuid.UUID `json:"org_id,omitempty"`
	AccountID *uuid.UUID `json:"account_id,omitempty"`
	Files     int64      `json:"files"`
	Bytes     int64      `json:"bytes"`
}

type usageResponse struct {
	Orgs       []Usage `json:"orgs"`
	Professors []Usage `json:"professors"`
}

// HandleUsage answers GET /app/admin/files/usage: bytes and file counts per
// org (org files) and per professor (professor files), largest first. Works
// without storage configured (it reads the database only).
func (s *Service) HandleUsage(w http.ResponseWriter, r *http.Request) error {
	a := actor(r)
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read); err != nil {
		return err
	}
	resp := usageResponse{Orgs: []Usage{}, Professors: []Usage{}}
	err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		orgs, err := q.OrgUsage(r.Context())
		if err != nil {
			return err
		}
		for _, o := range orgs {
			resp.Orgs = append(resp.Orgs, Usage{OrgID: &o.OrgID, Files: o.Files, Bytes: o.Bytes})
		}
		profs, err := q.ProfessorUsage(r.Context())
		for _, p := range profs {
			resp.Professors = append(resp.Professors, Usage{AccountID: &p.AccountID, Files: p.Files, Bytes: p.Bytes})
		}
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, resp)
}

// CheckCourseFile checks a course file the API stores itself (MCP-T09: a
// file sent in a tool call, or fetched from a public address) as
// SignCourseFile checks an upload: its cleaned name and the env limits.
// It answers the name to keep and the type to store. Errors: invalid_name,
// invalid_size, type_not_allowed, file_too_large, files_not_configured.
func (s *Service) CheckCourseFile(name string, size int64) (string, string, error) {
	if s.store == nil {
		return "", "", ErrNotConfigured
	}
	name, ext, err := cleanName(name)
	if err != nil {
		return "", "", err
	}
	if size < 1 {
		return "", "", httpx.BadRequest("invalid_size", "the file is empty")
	}
	if err := s.defaults.check(ext, size); err != nil {
		return "", "", err
	}
	return name, ContentType(ext), nil
}

// MaxCourseFileBytes is the env's cap on a course file (UPLOAD_MAX_BYTES).
func (s *Service) MaxCourseFileBytes() int64 { return s.defaults.MaxBytes }

// RecordCourseFile records, in q (the caller's transaction, in the
// professor's scope), a course file of owner whose object the API has put
// at key itself: uploaded at once, like a confirmed upload.
func RecordCourseFile(ctx context.Context, q *dbq.Queries, owner, id uuid.UUID, name, mime string, size int64) (dbq.File, error) {
	f, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: id, OwnerKind: OwnerProfessor, OwnerID: owner, Purpose: PurposeCourseFile,
		ObjectKey: ProfessorObjectKey(owner, id), Name: name, Mime: mime, Size: size})
	if err != nil {
		return dbq.File{}, err
	}
	if err := q.MarkProfessorFileUploaded(ctx, dbq.MarkProfessorFileUploadedParams{ID: id, OwnerID: owner}); err != nil {
		return dbq.File{}, err
	}
	return f, nil
}

// StoreWrittenExamCopy stores data, sent in the request itself, as a
// professor's written exam scan in their active org (the limits of an
// upload of that purpose), and records it not yet uploaded: attaching it
// marks it uploaded, and an unattached one is cleaned like any upload.
func (s *Service) StoreWrittenExamCopy(ctx context.Context, a auth.Actor, name string, data []byte) (dbq.File, error) {
	if s.store == nil {
		return dbq.File{}, ErrNotConfigured
	}
	if a.Kind != db.RoleProfessor {
		return dbq.File{}, httpx.Forbidden(authz.CodeForbidden)
	}
	name, ext, err := cleanName(name)
	if err != nil {
		return dbq.File{}, err
	}
	org := a.ActiveOrgID
	var f dbq.File
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		o, err := q.GetOrg(ctx, org)
		if err != nil {
			return err
		}
		l := s.OrgLimits(o)
		l.MaxBytes, l.Types = min(l.MaxBytes, WrittenExamCopyMaxBytes), WrittenExamCopyTypes
		if err := l.check(ext, int64(len(data))); err != nil {
			return err
		}
		id := db.NewID()
		f, err = q.CreateFile(ctx, dbq.CreateFileParams{
			ID: id, OwnerKind: OwnerOrg, OrgID: &org, OwnerID: a.AccountID, Purpose: PurposeWrittenExamCopy,
			ObjectKey: "orgs/" + org.String() + "/" + id.String(), Name: name, Mime: ContentType(ext), Size: int64(len(data)),
		})
		return err
	})
	if err != nil {
		return f, err
	}
	return f, s.store.Put(ctx, f.ObjectKey, data, f.Mime)
}
