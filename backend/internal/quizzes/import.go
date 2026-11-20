package quizzes

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxImport is the number of quizzes one import takes at most (M3-T12).
const MaxImport = 50

// Imported counts what an import did.
type Imported struct {
	Quizzes int `json:"quizzes"`
	// QuestionsCopied: questions copied into the target course's bank;
	// QuestionsReused: questions of that bank the new quizzes use as they are
	// (the same course, or a copy made before, or the original of a copy).
	QuestionsCopied int `json:"questions_copied"`
	QuestionsReused int `json:"questions_reused"`
	// ItemsLeftOut: items whose question is retired (in the source, or its
	// copy in the target): a retired question joins no other quiz.
	ItemsLeftOut int `json:"items_left_out"`
	// Pools: draws copied; PoolsShort: of those, the ones left with fewer
	// candidates than they draw (the copy is a draft; its publish refuses
	// until the professor fixes the draw). Candidates left out count in
	// ItemsLeftOut.
	Pools      int `json:"pools"`
	PoolsShort int `json:"pools_short"`
}

// lockCourses takes the courses' row locks in id order (as the course
// section copy does): the banks hold still, and two imports the other way
// round cannot deadlock.
func lockCourses(r *http.Request, q *dbq.Queries, a auth.Actor, ids ...uuid.UUID) error {
	slices.SortFunc(ids, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	for _, id := range slices.Compact(ids) {
		if _, err := q.GetCourseForUpdate(r.Context(), dbq.GetCourseForUpdateParams{ID: id, OwnerID: a.AccountID}); err != nil {
			return noRows(err)
		}
	}
	return nil
}

// changed is the refusal of an import whose source moved meanwhile (the
// source class is not locked: its course may have changed between its read
// and the courses' locks), so that a copy came short: nothing is written.
func changed() error {
	return httpx.Conflict("invalid_items", "the source class changed: pick again")
}

// importQuizzes answers POST /app/classes/{id}/quizzes/import
// {source_class_id, quiz_ids}: copies of those quizzes of another of the
// professor's classes in this org (any state; the source may be archived)
// become drafts of this class: title and rules kept, no window, no category,
// no extensions, attempts or results; the items in order with their points.
// Another course's questions are mapped to this class's course: a copy made
// before (or the origin of a copy, whatever courses it came through) is
// reused, else the question is copied into the bank (copied_from: its
// origin), once; its prompt's images are shared with the
// course (course_files, ref_count + 1). Retired questions are left out. The
// draws are copied with their candidates mapped the same way (M10-T01b). One
// transaction. 201 {quizzes, copied}.
//
// 400 invalid_source (the same class), invalid_items (1 to 50 distinct
// quizzes of the source); 404 another professor's class or another org's;
// 409 too_many (past MaxQuizzes, or the bank's cap), class_read_only,
// file_gone, invalid_items (the source changed meanwhile).
func (s *Service) importQuizzes(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		SourceClassID uuid.UUID   `json:"source_class_id"`
		QuizIDs       []uuid.UUID `json:"quiz_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if len(in.QuizIDs) == 0 || len(in.QuizIDs) > MaxImport {
		return httpx.BadRequest("invalid_items", "pick 1 to 50 quizzes")
	}
	for i, x := range in.QuizIDs {
		if slices.Contains(in.QuizIDs[:i], x) {
			return httpx.BadRequest("invalid_items", "a quiz is picked once")
		}
	}
	ctx := r.Context()
	// The target first: another professor's is 404, a read-only one 409.
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	if in.SourceClassID == c.ID {
		return httpx.BadRequest("invalid_source", "import from another of your classes")
	}
	src, err := classes.Owned(ctx, q, a, in.SourceClassID)
	if err != nil {
		return err
	}
	same := src.CourseID == c.CourseID
	// Class, then courses (id order), then the source quizzes.
	if err := lockCourses(r, q, a, c.CourseID, src.CourseID); err != nil {
		return err
	}
	picked, err := q.LockImportQuizzes(ctx, dbq.LockImportQuizzesParams{Ids: in.QuizIDs, ClassID: src.ID, OrgID: src.OrgID})
	if err != nil {
		return err
	}
	if len(picked) != len(in.QuizIDs) {
		return httpx.BadRequest("invalid_items", "pick quizzes of the source class")
	}
	n, err := q.CountQuizzes(ctx, dbq.CountQuizzesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if int(n)+len(picked) > MaxQuizzes {
		return httpx.Conflict("too_many", "this class would have too many quizzes")
	}
	items, err := q.ImportSourceItems(ctx, dbq.ImportSourceItemsParams{OwnerID: a.AccountID, QuizIds: in.QuizIDs, OrgID: src.OrgID})
	if err != nil {
		return err
	}

	// The draws (M10-T01b): their candidates are mapped exactly as items.
	pools, err := q.ImportSourcePools(ctx, dbq.ImportSourcePoolsParams{QuizIds: in.QuizIDs, OrgID: src.OrgID})
	if err != nil {
		return err
	}
	cands, err := q.ImportSourcePoolQuestions(ctx, dbq.ImportSourcePoolQuestionsParams{OwnerID: a.AccountID, QuizIds: in.QuizIDs, OrgID: src.OrgID})
	if err != nil {
		return err
	}

	// Each source question once, in the order met (items, then candidates); a
	// retired one has no target. Its origin is the question it was first
	// copied from (or itself).
	var questions []uuid.UUID
	origin := map[uuid.UUID]uuid.UUID{}
	meet := func(id uuid.UUID, retired bool, copiedFrom *uuid.UUID) {
		if _, ok := origin[id]; !retired && !ok {
			origin[id] = id
			if copiedFrom != nil {
				origin[id] = *copiedFrom
			}
			questions = append(questions, id)
		}
	}
	for _, it := range items {
		meet(it.QuestionID, it.Retired, it.CopiedFrom)
	}
	for _, c := range cands {
		meet(c.QuestionID, c.Retired, c.CopiedFrom)
	}
	target := make(map[uuid.UUID]uuid.UUID, len(questions))
	var copySrc, copyDst []uuid.UUID
	if same {
		for _, x := range questions {
			target[x] = x
		}
	} else if len(questions) > 0 {
		matches, err := q.ImportQuestionMatches(ctx, dbq.ImportQuestionMatchesParams{CourseID: c.CourseID, OwnerID: a.AccountID, Ids: questions})
		if err != nil {
			return err
		}
		found := make(map[uuid.UUID]dbq.ImportQuestionMatchesRow, len(matches))
		for _, m := range matches {
			found[m.SourceID] = m
		}
		// One target per origin: a second source question of the same origin
		// (two copies of one question in the source course) is left out, as a
		// quiz has a question once and the bank one copy of an origin.
		taken := map[uuid.UUID]bool{}
		for _, x := range questions {
			if taken[origin[x]] {
				continue
			}
			taken[origin[x]] = true
			m, ok := found[x]
			switch {
			case ok && m.Retired: // its copy here is retired: left out
			case ok:
				target[x] = m.TargetID
			default:
				dst := db.NewID()
				target[x] = dst
				copySrc, copyDst = append(copySrc, x), append(copyDst, dst)
			}
		}
	}
	copied := Imported{Quizzes: len(picked), QuestionsCopied: len(copySrc), QuestionsReused: len(target) - len(copySrc)}
	if len(copySrc) > 0 {
		if err := s.copyQuestions(r, q, a, src.CourseID, c.CourseID, copySrc, copyDst); err != nil {
			return err
		}
	}

	// The new drafts, in the source's order of creation: the list (newest
	// first) shows them as the source does.
	slices.SortFunc(picked, func(x, y dbq.LockImportQuizzesRow) int {
		if d := x.CreatedAt.Compare(y.CreatedAt); d != 0 {
			return d
		}
		return strings.Compare(x.ID.String(), y.ID.String())
	})
	srcQuizzes := make([]uuid.UUID, 0, len(picked))
	dstQuizzes := make([]uuid.UUID, 0, len(picked))
	for _, p := range picked {
		srcQuizzes, dstQuizzes = append(srcQuizzes, p.ID), append(dstQuizzes, db.NewID())
	}
	if k, err := q.ImportQuizzes(ctx, dbq.ImportQuizzesParams{Dst: dstQuizzes, OrgID: c.OrgID, ClassID: c.ID, Src: srcQuizzes, SourceClassID: src.ID}); err != nil {
		return err
	} else if int(k) != len(picked) {
		return changed()
	}
	want := 0
	for _, it := range items {
		if _, ok := target[it.QuestionID]; ok {
			want++
		}
	}
	// The draws' candidates with a target, per source draw.
	wantCands := 0
	left := map[uuid.UUID]int{}
	for _, c := range cands {
		if _, ok := target[c.QuestionID]; ok {
			wantCands++
			left[c.PoolID]++
		}
	}
	copied.ItemsLeftOut = len(items) - want + len(cands) - wantCands
	if want > 0 || len(pools) > 0 {
		srcQ := make([]uuid.UUID, 0, len(target))
		dstQ := make([]uuid.UUID, 0, len(target))
		for x, t := range target {
			srcQ, dstQ = append(srcQ, x), append(dstQ, t)
		}
		k, err := q.ImportQuizItems(ctx, dbq.ImportQuizItemsParams{DstQuizzes: dstQuizzes, OrgID: c.OrgID, ClassID: c.ID, SrcQuizzes: srcQuizzes,
			SrcQuestions: srcQ, DstQuestions: dstQ, CourseID: c.CourseID, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		if int(k) != want {
			return changed()
		}
		if len(pools) > 0 {
			srcP := make([]uuid.UUID, 0, len(pools))
			dstP := make([]uuid.UUID, 0, len(pools))
			for _, p := range pools {
				srcP, dstP = append(srcP, p.ID), append(dstP, db.NewID())
				copied.Pools++
				if left[p.ID] < int(p.PickCount) {
					copied.PoolsShort++
				}
			}
			k, err := q.ImportQuizPools(ctx, dbq.ImportQuizPoolsParams{DstPools: dstP, DstQuizzes: dstQuizzes, OrgID: c.OrgID, ClassID: c.ID,
				SrcPools: srcP, SrcQuizzes: srcQuizzes, SrcQuestions: srcQ, DstQuestions: dstQ, CourseID: c.CourseID, OwnerID: a.AccountID})
			if err != nil {
				return err
			}
			if int(k) != len(pools) {
				return changed()
			}
			if wantCands > 0 {
				k, err := q.ImportQuizPoolQuestions(ctx, dbq.ImportQuizPoolQuestionsParams{DstPools: dstP, OrgID: c.OrgID, SrcPools: srcP,
					SrcQuestions: srcQ, DstQuestions: dstQ, CourseID: c.CourseID, OwnerID: a.AccountID})
				if err != nil {
					return err
				}
				if int(k) != wantCands {
					return changed()
				}
			}
		}
	}
	if err := q.SetImportedMaxPoints(ctx, dbq.SetImportedMaxPointsParams{Ids: dstQuizzes, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	meta := map[string]any{
		"source_class": src.ID, "quizzes": copied.Quizzes, "questions_copied": copied.QuestionsCopied,
		"questions_reused": copied.QuestionsReused, "left_out": copied.ItemsLeftOut,
	}
	if copied.Pools > 0 {
		meta["pools"], meta["pools_short"] = copied.Pools, copied.PoolsShort
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.imported", "class", c.ID, meta); err != nil {
		return err
	}
	rows, err := q.ListQuizzes(ctx, dbq.ListQuizzesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	now := s.now()
	out := make([]Summary, 0, len(dstQuizzes))
	for _, x := range rows {
		if slices.Contains(dstQuizzes, x.ID) {
			out = append(out, Summary{ID: x.ID, Title: x.Title, State: Effective(x.State, x.OpensAt, x.ClosesAt, now), CategoryID: x.CategoryID,
				OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, TimeLimit: minutes(x.TimeLimitS), MaxAttempts: x.MaxAttempts, Questions: x.Questions,
				MaxPoints: x.MaxPoints, UpdatedAt: x.UpdatedAt})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusCreated, struct {
		Quizzes []Summary `json:"quizzes"`
		Copied  Imported  `json:"copied"`
	}{out, copied})
}

// copyQuestions copies src (questions of course from) into course to as dst,
// within the bank's caps (409 too_many), and links the course files their
// prompts show to the course, as the course section copy does: the file
// rows locked in id order, a file the course already uses not counted twice.
// The caller holds both courses' locks.
func (s *Service) copyQuestions(r *http.Request, q *dbq.Queries, a auth.Actor, from, to uuid.UUID, src, dst []uuid.UUID) error {
	ctx := r.Context()
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: to, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if int(n.Active)+len(src) > courses.MaxQuestions || int(n.Total)+len(src) > courses.MaxAllQuestions {
		return httpx.Conflict("too_many", "the course's question bank would have too many questions")
	}
	used, err := q.ImportQuestionFiles(ctx, dbq.ImportQuestionFilesParams{CourseID: from, OwnerID: a.AccountID, Ids: src})
	if err != nil {
		return err
	}
	if len(used) > 0 {
		if _, err := q.LockProfessorFiles(ctx, dbq.LockProfessorFilesParams{Ids: used, OwnerID: a.AccountID}); err != nil {
			return err
		}
		linked, err := q.LinkCourseFiles(ctx, dbq.LinkCourseFilesParams{CourseID: to, OwnerID: a.AccountID, Ids: used})
		if err != nil {
			return err
		}
		if len(linked) > 0 {
			k, err := q.AddProfessorFileRefs(ctx, dbq.AddProfessorFileRefsParams{Ids: linked, OwnerID: a.AccountID})
			if err != nil {
				return err
			}
			if int(k) != len(linked) {
				return httpx.Conflict("file_gone", "a file of the source course is no longer available")
			}
		}
	}
	k, err := q.ImportCopyQuestions(ctx, dbq.ImportCopyQuestionsParams{Dst: dst, TargetID: to, OwnerID: a.AccountID, Src: src, SourceID: from})
	if err != nil {
		return err
	}
	if int(k) != len(src) {
		return changed()
	}
	return nil
}
