package courses

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxCopyQuestions bounds the questions one bank copy picks (M10-T04b).
const MaxCopyQuestions = 200

// QuestionCopy is one question a bank copy created: Source in the source
// course, ID its copy.
type QuestionCopy struct {
	Source uuid.UUID `json:"source_id"`
	ID     uuid.UUID `json:"id"`
}

// QuestionsCopied is the answer of a bank copy.
type QuestionsCopied struct {
	Questions []QuestionCopy `json:"questions"`
	Copied    struct {
		Questions int `json:"questions"`
		// Files: the files the target course now uses that it did not.
		Files int `json:"files"`
	} `json:"copied"`
	// Skipped: picked questions not copied. Retired: retired in the source.
	// Existing: the target bank already holds the question or a copy of it
	// (the same origin, retired ones included).
	Skipped struct {
		Retired  []uuid.UUID `json:"retired"`
		Existing []uuid.UUID `json:"existing"`
	} `json:"skipped"`
}

// copyQuestions answers POST /app/courses/{id}/questions/copy {source_id,
// question_ids} (M10-T04b): copies of those questions of the source go into
// this course's bank (the professor's own course). The source is another of
// the professor's courses or one shared with them at role copy or edit. A
// copy keeps the kind, prompt, data, answer key, points and tags; its
// copied_from names the origin (the source's copied_from, or the source), so
// a question already in the bank by origin is not copied again (skipped,
// existing), nor is a retired one (skipped, retired). The prompts' images
// follow as the section copy's files do (copyFiles). A rubric's snapshot
// stays between the professor's own courses only; AI drafts are not
// questions and never copied. 200 QuestionsCopied.
//
// 400 invalid_source (the same course), invalid_selection (empty, over
// MaxCopyQuestions, or not the source's), too_large (past MaxCopyBytes);
// 403 forbidden (a source shared at role read); 404 not_found (a source
// neither the professor's nor shared with them); 409 too_many (past
// MaxQuestions / MaxAllQuestions), file_gone, invalid_selection (the source
// changed meanwhile: a question went or was retired, or a copied prompt shows
// a source file the copy did not map).
func (s *Service) copyQuestions(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		SourceID    uuid.UUID   `json:"source_id"`
		QuestionIDs []uuid.UUID `json:"question_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	target := ca.CourseID
	if in.SourceID == target {
		return httpx.BadRequest("invalid_source", "copy from another course")
	}
	lim := s.copyLimits
	ids := make([]uuid.UUID, 0, len(in.QuestionIDs))
	seen := make(map[uuid.UUID]bool, len(in.QuestionIDs))
	for _, id := range in.QuestionIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > lim.Questions {
		return httpx.BadRequest("invalid_selection", "pick 1 to 200 questions")
	}
	ctx := r.Context()
	src, err := lockForCopy(ctx, q, a, ca, in.SourceID)
	if err != nil {
		return err
	}
	rows, err := q.CopySourceQuestions(ctx, dbq.CopySourceQuestionsParams{Ids: ids, CourseID: src.CourseID, OwnerID: src.Owner})
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return httpx.BadRequest("invalid_selection", "pick questions of the source course")
	}
	var out QuestionsCopied
	out.Questions = []QuestionCopy{}
	out.Skipped.Retired, out.Skipped.Existing = []uuid.UUID{}, []uuid.UUID{}
	origins := make([]uuid.UUID, 0, len(rows))
	for _, x := range rows {
		if !x.Retired {
			origins = append(origins, x.Origin)
		}
	}
	held, err := q.TargetQuestionOrigins(ctx, dbq.TargetQuestionOriginsParams{CourseID: target, OwnerID: ca.Owner, Origins: origins})
	if err != nil {
		return err
	}
	has := make(map[uuid.UUID]bool, len(held))
	for _, o := range held {
		has[o] = true
	}
	var src2, dst []uuid.UUID
	bytes := 0
	for _, x := range rows {
		switch {
		case x.Retired:
			out.Skipped.Retired = append(out.Skipped.Retired, x.ID)
		case has[x.Origin]:
			out.Skipped.Existing = append(out.Skipped.Existing, x.ID)
		default:
			has[x.Origin] = true // two picked copies of one origin: the first
			src2, dst = append(src2, x.ID), append(dst, db.NewID())
			out.Questions = append(out.Questions, QuestionCopy{Source: x.ID, ID: dst[len(dst)-1]})
			bytes += int(x.Bytes)
		}
	}
	if bytes > lim.Bytes {
		return httpx.BadRequest("too_large", "copy at most 5 MB of questions at once")
	}
	if len(src2) > 0 {
		n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: target, OwnerID: ca.Owner})
		if err != nil {
			return err
		}
		if int(n.Active)+len(src2) > MaxQuestions || int(n.Total)+len(src2) > MaxAllQuestions {
			return httpx.Conflict("too_many", "the course's question bank would have too many questions")
		}
		used, err := q.ImportQuestionFiles(ctx, dbq.ImportQuestionFilesParams{CourseID: src.CourseID, OwnerID: src.Owner, Ids: src2})
		if err != nil {
			return err
		}
		fm, err := copyFiles(ctx, q, ca, src, used)
		if err != nil {
			return err
		}
		k, err := q.CopyBankQuestions(ctx, dbq.CopyBankQuestionsParams{Src: src2, Dst: dst, TargetID: target, OwnerID: ca.Owner,
			SourceID: src.CourseID, SourceOwnerID: src.Owner, FileSrc: fm.from, FileDst: fm.to, KeepRubric: src.IsOwner()})
		if err != nil {
			return err
		}
		if int(k) != len(src2) {
			return httpx.Conflict("invalid_selection", "the source course changed")
		}
		// A prompt edited since the mapping was read may show a source file
		// the copy did not map: refused, the transaction rolls back.
		u, err := q.CopiedQuestionsUnmappedFiles(ctx, dbq.CopiedQuestionsUnmappedFilesParams{Ids: dst, TargetID: target, OwnerID: ca.Owner,
			SourceID: src.CourseID, SourceOwnerID: src.Owner})
		if err != nil {
			return err
		}
		if u > 0 {
			return httpx.Conflict("invalid_selection", "the source course changed")
		}
		out.Copied.Questions, out.Copied.Files = len(src2), fm.linked
	}
	if out.Copied.Questions == 0 {
		return httpx.JSON(w, http.StatusOK, out) // nothing written
	}
	if err := audit.Platform(ctx, q, a, "course.questions_copied", "course", target, map[string]any{
		"source": src.CourseID, "source_owner": src.Owner, "questions": out.Copied.Questions, "files": out.Copied.Files,
		"retired": len(out.Skipped.Retired), "existing": len(out.Skipped.Existing),
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}
