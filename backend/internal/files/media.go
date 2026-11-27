package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // the decoders the image check accepts
	_ "image/png"
	"io"
	"time"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

// Logos and banners (MD-T01s, docs/specs/files.md "Logos and banners"): one
// logo and one banner per org, course and class. Org and class media are org
// files, course media the course owner's professor files. The browser
// resizes and re-encodes them (MD-T02); the server checks them when they are
// set (CheckMedia) and shows them through presigned URLs in the entity's
// own answers (MediaURL).
const (
	// PurposeOrgBanner is an org's banner, set by the platform admin (like
	// the logo, PurposeOrgLogo).
	PurposeOrgBanner = "org_banner"
	// PurposeCourseLogo and PurposeCourseBanner are a course's, uploaded by
	// its owner (professor files, no org).
	PurposeCourseLogo   = "course_logo"
	PurposeCourseBanner = "course_banner"
	// PurposeClassLogo and PurposeClassBanner are a class's, uploaded by its
	// owner in the class's org (org files).
	PurposeClassLogo   = "class_logo"
	PurposeClassBanner = "class_banner"
)

// The two slots of an org, a course or a class.
const (
	SlotLogo   = "logo"
	SlotBanner = "banner"
)

// BannerMaxBytes caps a banner (LogoMaxBytes caps a logo).
const BannerMaxBytes = 1 << 20

const (
	// mediaBucket rounds the signing time down, so one URL serves a whole
	// hour and the browser caches the image (decision 7).
	mediaBucket = time.Hour
	// mediaTTL keeps a URL signed at the start of the hour valid for at
	// least the hour it is handed out in.
	mediaTTL = 2 * time.Hour
	// MediaCacheControl is the Cache-Control the storage answers a media
	// GET with (signed into the URL as response-cache-control).
	MediaCacheControl = "private, max-age=3600"
)

// The bounds of the image check (decision 5).
const (
	logoMinSide     = 32
	logoMaxSide     = 512
	bannerMinWidth  = 900
	bannerMaxWidth  = 1500
	bannerRatio     = 3 // width / height
	bannerTolerance = 1 // percent
)

// imageFormats maps a media file's stored type to the format its bytes must
// decode as (image.DecodeConfig's name).
var imageFormats = map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/webp": "webp"}

var (
	errInvalidImage    = httpx.BadRequest("invalid_image", "the file is not a PNG, JPEG or WebP image of its extension's type")
	errImageDimensions = httpx.BadRequest("image_dimensions", "a logo has sides of 32 to 512 px; a banner is 900 to 1500 px wide, three times as wide as high")
	// ErrInvalidMediaFile refuses a file_id that is not an upload of the
	// slot's purpose for this org, course or class.
	ErrInvalidMediaFile = httpx.BadRequest("invalid_file_id", "file_id is not an image uploaded for this slot")
)

// MediaSlot parses a {slot} path value: logo or banner, anything else 404.
func MediaSlot(s string) (string, error) {
	if s != SlotLogo && s != SlotBanner {
		return "", httpx.NotFound("not_found")
	}
	return s, nil
}

// MediaPurpose is the purpose of entity's ("org", "course", "class") slot.
func MediaPurpose(entity, slot string) string { return entity + "_" + slot }

// mediaSlot is the slot of a media purpose; ok is false for any other one.
func mediaSlot(purpose string) (slot string, ok bool) {
	switch purpose {
	case PurposeOrgLogo, PurposeCourseLogo, PurposeClassLogo:
		return SlotLogo, true
	case PurposeOrgBanner, PurposeCourseBanner, PurposeClassBanner:
		return SlotBanner, true
	}
	return "", false
}

// mediaLimits are a slot's upload limits over base (the org's or the env's
// size): the raster types, whatever base allows, and the slot's cap.
func mediaLimits(base Limits, slot string) Limits {
	capBytes := int64(LogoMaxBytes)
	if slot == SlotBanner {
		capBytes = BannerMaxBytes
	}
	return Limits{MaxBytes: min(base.MaxBytes, capBytes), Types: LogoTypes}
}

// OrgObjectKey is the object key of an org file.
func OrgObjectKey(org, id uuid.UUID) string { return "orgs/" + org.String() + "/" + id.String() }

// ProfessorObjectKey is the object key of a professor file.
func ProfessorObjectKey(owner, id uuid.UUID) string {
	return "professors/" + owner.String() + "/" + id.String()
}

// SignMedia records a media upload of purpose by uploader and signs its PUT,
// in q's transaction (the caller's checks done): an org file of org when org
// is set, else a professor file of uploader. Errors: invalid_name,
// invalid_size, type_not_allowed, file_too_large, files_not_configured.
func (s *Service) SignMedia(ctx context.Context, q *dbq.Queries, purpose string, org *dbq.Org, uploader uuid.UUID, name string, size int64) (Signed, error) {
	if s.store == nil {
		return Signed{}, ErrNotConfigured
	}
	slot, ok := mediaSlot(purpose)
	if !ok {
		return Signed{}, fmt.Errorf("files: %q is not a media purpose", purpose)
	}
	name, ext, err := cleanName(name)
	if err != nil {
		return Signed{}, err
	}
	if size < 1 {
		return Signed{}, httpx.BadRequest("invalid_size", "size must be a positive number of bytes")
	}
	base := s.defaults
	if org != nil {
		base = s.OrgLimits(*org)
	}
	if err := mediaLimits(base, slot).check(ext, size); err != nil {
		return Signed{}, err
	}
	id := db.NewID()
	p := dbq.CreateFileParams{ID: id, OwnerKind: OwnerProfessor, OwnerID: uploader, Purpose: purpose,
		ObjectKey: MediaUploadKey(ProfessorObjectKey(uploader, id)), Name: name, Mime: ContentType(ext), Size: size}
	if org != nil {
		p.OwnerKind, p.OrgID, p.ObjectKey = OwnerOrg, &org.ID, MediaUploadKey(OrgObjectKey(org.ID, id))
	}
	f, err := q.CreateFile(ctx, p)
	if err != nil {
		return Signed{}, err
	}
	return Signed{File: ViewOf(f), Upload: s.store.PresignPut(f.ObjectKey, f.Size, f.Mime, uploadTTL)}, nil
}

// MediaUploadKey is the key a media upload is signed for: the file's own key
// (OrgObjectKey, ProfessorObjectKey) plus ".upload". The browser's presigned
// PUT covers that key only (for 15 minutes); the checked bytes are written by
// the server to the file's own key (CheckMedia), which no presigned PUT ever
// covers, so what a slot shows is what was checked.
func MediaUploadKey(key string) string { return key + mediaUploadSuffix }

// mediaUploadSuffix ends a media upload's key (MediaUploadKey). Deleting a
// row at that key also deletes its checked copy (DeleteObjectHandler).
const mediaUploadSuffix = ".upload"

// mediaKey is the key a media file is shown from.
func mediaKey(f dbq.File) string {
	if f.OrgID != nil {
		return OrgObjectKey(*f.OrgID, f.ID)
	}
	return ProfessorObjectKey(f.OwnerID, f.ID)
}

// MediaKeyOK says whether f's object key is a media file's: its upload key,
// or its own key once checked (an org logo set before MD-T01s too).
func MediaKeyOK(f dbq.File) bool {
	return f.ObjectKey == mediaKey(f) || f.ObjectKey == MediaUploadKey(mediaKey(f))
}

// CheckMedia runs, outside any transaction (round trips to the bucket),
// before a slot takes a file that is not already in it (setting the current
// file again skips it; a file set before MD-T01s is checked when it is set
// again into an empty slot or replaces another). Decision 5: the object is
// in the bucket with the signed size and type (CheckUploaded), then it is
// read (at most its slot's cap) and decoded, header first, so dimensions out
// of bounds are refused before any pixel is decoded. An upload's checked
// bytes are then written by the server to the file's own key (MediaUploadKey);
// the slot's transaction points the row at it (AdoptMedia). Errors:
// upload_missing, upload_mismatch, invalid_image, image_dimensions.
func (s *Service) CheckMedia(ctx context.Context, f dbq.File) error {
	data, err := s.readMedia(ctx, f)
	if err != nil {
		return err
	}
	if key := mediaKey(f); f.ObjectKey != key {
		if err := s.store.Put(ctx, key, data, f.Mime); err != nil {
			return fmt.Errorf("files: publish %s: %w", f.ID, err)
		}
	}
	return nil
}

// AdoptMedia points f's row at the checked copy CheckMedia wrote (its own
// key) and queues the upload's object for deletion, in the slot's
// transaction. A file already at its own key is left alone.
func AdoptMedia(ctx context.Context, q *dbq.Queries, f dbq.File) error {
	key := mediaKey(f)
	if f.ObjectKey == key {
		return nil
	}
	// The definer moves it only from exactly key + ".upload", in the
	// caller's scope; "" when there is nothing to move (moved meanwhile by
	// another set of the same file).
	from, err := q.AdoptMediaFile(ctx, f.ID)
	if err != nil || from == "" {
		return err
	}
	return enqueueDelete(ctx, q, from)
}

// enqueueDelete queues the removal of key from the bucket in q's
// transaction (files.delete_object: only once no row names the key).
func enqueueDelete(ctx context.Context, q *dbq.Queries, key string) error {
	payload, err := json.Marshal(DeleteObjectPayload{Key: key})
	if err != nil {
		return err
	}
	return q.EnqueueJob(ctx, dbq.EnqueueJobParams{ID: db.NewID(), Kind: KindDeleteObject, Payload: payload,
		RunAt: time.Now(), MaxAttempts: int32(jobs.DefaultMaxAttempts)})
}

// readMedia reads and checks f (CheckMedia's check): its bytes.
func (s *Service) readMedia(ctx context.Context, f dbq.File) ([]byte, error) {
	slot, ok := mediaSlot(f.Purpose)
	if !ok {
		return nil, fmt.Errorf("files: %q is not a media purpose", f.Purpose)
	}
	limit := int64(LogoMaxBytes)
	if slot == SlotBanner {
		limit = BannerMaxBytes
	}
	if f.Size > limit {
		return nil, errInvalidImage
	}
	rc, err := s.Open(ctx, f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("files: read %s: %w", f.ID, err)
	}
	if int64(len(data)) != f.Size {
		return nil, httpx.Conflict("upload_mismatch", "the stored file does not match the upload")
	}
	return data, checkImage(data, f.Mime, slot)
}

// checkImage decodes data as an image of type mime for slot.
func checkImage(data []byte, mime, slot string) error {
	want, ok := imageFormats[mime]
	if !ok {
		return errInvalidImage
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != want {
		return errInvalidImage
	}
	// A WebP's DecodeConfig reports its VP8X canvas, not its frame: the
	// frame's own header must say the same before anything is decoded.
	if format == "webp" {
		w, h, ok := webpFrameSize(data)
		if !ok || w != cfg.Width || h != cfg.Height {
			return errInvalidImage
		}
	}
	if !mediaDimensions(slot, cfg.Width, cfg.Height) {
		return errImageDimensions
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return errInvalidImage
	}
	return nil
}

// webpFrameSize reads a still WebP's RIFF chunks: the size its first VP8
// (lossy key frame) or VP8L (lossless) frame header declares; not ok for an
// animation, a malformed chunk, no frame, or a frame that differs from the
// VP8X canvas when there is one.
func webpFrameSize(data []byte) (w, h int, ok bool) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	canvasW, canvasH := 0, 0
	for p := 12; p+8 <= len(data); {
		n := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		if n < 0 || n > len(data)-p-8 {
			return 0, 0, false
		}
		b := data[p+8 : p+8+n]
		switch string(data[p : p+4]) {
		case "VP8X":
			if len(b) != 10 {
				return 0, 0, false
			}
			canvasW = 1 + (int(b[4]) | int(b[5])<<8 | int(b[6])<<16)
			canvasH = 1 + (int(b[7]) | int(b[8])<<8 | int(b[9])<<16)
		case "ANIM", "ANMF":
			return 0, 0, false
		case "VP8 ":
			if len(b) < 10 || b[0]&1 != 0 || b[3] != 0x9d || b[4] != 0x01 || b[5] != 0x2a {
				return 0, 0, false
			}
			w, h = int(binary.LittleEndian.Uint16(b[6:8])&0x3fff), int(binary.LittleEndian.Uint16(b[8:10])&0x3fff)
		case "VP8L":
			if len(b) < 5 || b[0] != 0x2f {
				return 0, 0, false
			}
			bits := binary.LittleEndian.Uint32(b[1:5])
			w, h = int(bits&0x3fff)+1, int(bits>>14&0x3fff)+1
		}
		if w != 0 {
			if canvasW != 0 && (w != canvasW || h != canvasH) {
				return 0, 0, false
			}
			return w, h, true
		}
		p += 8 + n + n&1
	}
	return 0, 0, false
}

// mediaDimensions says whether w × h fits slot.
func mediaDimensions(slot string, w, h int) bool {
	if slot == SlotLogo {
		return w >= logoMinSide && w <= logoMaxSide && h >= logoMinSide && h <= logoMaxSide
	}
	if w < bannerMinWidth || w > bannerMaxWidth || h < 1 {
		return false
	}
	d := w - bannerRatio*h
	if d < 0 {
		d = -d
	}
	return 100*d <= bannerTolerance*bannerRatio*h
}

// MediaURL is the presigned GET of a media object: signed at the start of
// the current UTC hour, valid mediaTTL, answered with MediaCacheControl, so
// it is the same URL for the whole hour. nil without storage (or service).
func (s *Service) MediaURL(key string) *string {
	if s == nil || s.store == nil {
		return nil
	}
	u := s.store.PresignMedia(key, s.now().UTC().Truncate(mediaBucket), mediaTTL, MediaCacheControl)
	return &u
}

// MediaEnabled says whether media URLs are signed (storage configured).
func (s *Service) MediaEnabled() bool { return s != nil && s.store != nil }

// OrgMediaURL is MediaURL of org file id (an org's or a class's slot); nil
// for an empty slot.
func (s *Service) OrgMediaURL(org uuid.UUID, id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	return s.MediaURL(OrgObjectKey(org, *id))
}

// ProfessorMediaURL is MediaURL of owner's file id (a course's slot); nil
// for an empty slot.
func (s *Service) ProfessorMediaURL(owner uuid.UUID, id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	return s.MediaURL(ProfessorObjectKey(owner, *id))
}

// Media is a class's images after the fallback (decision 6): each slot the
// class's own, else its course's, else none. *From says whose ("class",
// "course"), set only with its URL.
type Media struct {
	LogoURL    *string `json:"logo_url"`
	LogoFrom   *string `json:"logo_from"`
	BannerURL  *string `json:"banner_url"`
	BannerFrom *string `json:"banner_from"`
}

// ClassMedia is the Media of a class of org with its own slots and those of
// its course (owned by courseOwner).
func (s *Service) ClassMedia(org uuid.UUID, classLogo, classBanner *uuid.UUID, courseOwner uuid.UUID, courseLogo, courseBanner *uuid.UUID) Media {
	var m Media
	m.LogoURL, m.LogoFrom = pickMedia(s.OrgMediaURL(org, classLogo), s.ProfessorMediaURL(courseOwner, courseLogo))
	m.BannerURL, m.BannerFrom = pickMedia(s.OrgMediaURL(org, classBanner), s.ProfessorMediaURL(courseOwner, courseBanner))
	return m
}

func pickMedia(own, course *string) (*string, *string) {
	from := func(s string) *string { return &s }
	switch {
	case own != nil:
		return own, from("class")
	case course != nil:
		return course, from("course")
	}
	return nil, nil
}

// MediaID parses a media id a definer returns as text ("" for none).
func MediaID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}
