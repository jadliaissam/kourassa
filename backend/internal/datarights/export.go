// Package datarights holds the student's data rights (M1-T23): the export
// of their own data (M1-T23a) and the purge of a pending account deletion
// (M1-T23b). The data download and deletion requests are withdrawn from the
// product (DR-T03s): no route serves them. The export's collection is kept,
// unrouted, with its tests, so the data it covers stays complete for when
// the feature is planned again. Spec: docs/specs/data-rights.md.
package datarights

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// rowLimit bounds each list of the export; a cut list says so (truncated).
const rowLimit = 10000

// Service runs the deletion sweeper and holds the export's collection.
type Service struct {
	pool  *pgxpool.Pool
	store files.Store // nil: file storage not configured
	now   func() time.Time
}

// Config is what a Service needs besides the pool.
type Config struct {
	Store files.Store // where the purge removes the student's files
}

// New returns a Service.
func New(pool *pgxpool.Pool, c Config) *Service {
	return &Service{pool: pool, store: c.Store, now: time.Now}
}

// Export is the export's data.json: everything the CSV files hold, and the
// account. No professor-written note and no participation mark is in it
// (Round 102).
type Export struct {
	GeneratedAt    time.Time       `json:"generated_at"`
	Account        Account         `json:"account"`
	Classes        []Class         `json:"classes"`
	Attendance     []Attendance    `json:"attendance"`
	Justifications []Justification `json:"justifications"`
	// Quizzes and grades (M3-T19a).
	Attempts []Attempt `json:"attempts"`
	Answers  []Answer  `json:"answers"`
	Grades   []Grade   `json:"grades"`
	// Labs (M4-T09a).
	LabAnswers []LabAnswer `json:"lab_answers"`
	// Help requests in live labs (UX10-T02s).
	LabHelp    []LabHelp   `json:"lab_help_requests"`
	LabReopens []LabReopen `json:"lab_reopens"`
	// Essay and code grades, assignments (M5-T07a).
	AnswerGrades         []AnswerGrade         `json:"answer_grades"`
	AssignmentRevisions  []AssignmentRevision  `json:"assignment_revisions"`
	AssignmentFiles      []AssignmentFile      `json:"assignment_files"`
	AssignmentFeedback   []AssignmentFeedback  `json:"assignment_feedback"`
	AssignmentExtensions []AssignmentExtension `json:"assignment_extensions"`

	// PDF annotations (UX9-T04s): on published assignments only.
	AssignmentAnnotations []AssignmentAnnotation `json:"assignment_annotations"`
	// Notifications, email preferences, absence alerts (M7-T08a).
	Notifications     []Notification     `json:"notifications"`
	NotificationPrefs []NotificationPref `json:"notification_prefs"`
	AbsenceAlerts     []AbsenceAlert     `json:"absence_alerts"`
	// Chat messages (M8-T06a): the student's own only.
	ChatMessages []ChatMessage `json:"chat_messages"`
	// Chat reactions (UX3-T01s): the emoji she reacted with.
	ChatReactions []ChatReaction `json:"chat_reactions"`
	// Item progress (M10-T08a): the course items she marked done.
	ItemProgress []ItemProgress `json:"item_progress"`
	// Badges (M11-T04a): the badges she earned; her leaderboard opt-in is
	// per class, in Classes.
	Badges []Badge `json:"badges"`
	// Projects / internships (M12-T07a).
	Projects        []Project        `json:"projects"`
	ProjectMeetings []ProjectMeeting `json:"project_meetings"`
	ProjectReports  []ProjectReport  `json:"project_reports"`
	// Project milestones (PX-T01s): the plan of her linked projects.
	ProjectMilestones []ProjectMilestone `json:"project_milestones"`
	// Presentations (PR-T01s): those she is assigned to, and her published
	// marks.
	Presentations     []Presentation     `json:"presentations"`
	PresentationMarks []PresentationMark `json:"presentation_marks"`
	// Surveys (SV-T02s): the answers of her identified responses, the
	// surveys she answered (anonymous ones too: whether, never what) and
	// her drafts (anonymous surveys' too). An anonymous response keeps no
	// link to her, so it is not here.
	SurveyAnswers       []SurveyAnswer        `json:"survey_answers"`
	SurveyParticipation []SurveyParticipation `json:"survey_participation"`
	SurveyDrafts        []SurveyDraft         `json:"survey_drafts"`
	// PhD supervision (M13-T06a): her records, their stages, yearly reports,
	// publications and conferences, and the comments she wrote.
	PhdRecords       []PhdRecord       `json:"phd_records"`
	PhdStages        []PhdStage        `json:"phd_stages"`
	PhdYearlyReports []PhdYearlyReport `json:"phd_yearly_reports"`
	PhdDeliverables  []PhdDeliverable  `json:"phd_deliverables"`
	PhdComments      []PhdComment      `json:"phd_comments"`
	// Truncated names the lists cut at rowLimit rows.
	Truncated []string `json:"truncated"`
}

// Account is the student's account and profile.
type Account struct {
	Organization    string     `json:"organization"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	DisplayName     string     `json:"display_name"`
	DisplayNameAr   *string    `json:"display_name_ar"`
	// The name parts (NM-T01s), null when unset.
	FirstName                    *string    `json:"first_name"`
	LastName                     *string    `json:"last_name"`
	FirstNameAr                  *string    `json:"first_name_ar"`
	LastNameAr                   *string    `json:"last_name_ar"`
	Locale                       string     `json:"locale"`
	Theme                        string     `json:"theme"`
	Phone                        *string    `json:"phone"`
	HasPhoto                     bool       `json:"has_photo"`
	CreatedAt                    time.Time  `json:"created_at"`
	LastSeenAt                   *time.Time `json:"last_seen_at"`
	InstitutionalID              *string    `json:"institutional_id"`
	InstitutionalIDConfirmedAt   *time.Time `json:"institutional_id_confirmed_at"`
	InstitutionalEmail           *string    `json:"institutional_email"`
	InstitutionalEmailVerifiedAt *time.Time `json:"institutional_email_verified_at"`
	// CalendarFeed: the account has an iCal feed (M7-T05b), created at
	// CalendarFeedCreatedAt; never its token or hash.
	CalendarFeed          bool       `json:"calendar_feed"`
	CalendarFeedCreatedAt *time.Time `json:"calendar_feed_created_at"`
}

// Class is one of the student's class memberships.
type Class struct {
	Title     string    `json:"title"`
	Professor string    `json:"professor"`
	Status    string    `json:"status"`
	JoinedAt  time.Time `json:"joined_at"`
	Groups    string    `json:"groups"`
	// LeaderboardOptin: she agreed to appear on the class's leaderboard
	// (M11-T02a; false once removed from the class).
	LeaderboardOptin bool `json:"leaderboard_optin"`
}

// Attendance is one of the student's attendance records.
type Attendance struct {
	Class            string     `json:"class"`
	SessionAt        *time.Time `json:"session_at"`
	Group            string     `json:"group"`
	Status           string     `json:"status"`
	CheckedInAt      *time.Time `json:"checked_in_at"`
	Source           string     `json:"source"`
	CorrectionReason *string    `json:"correction_reason"`
	CheckInIP        string     `json:"check_in_ip"`
	CheckInUserAgent *string    `json:"check_in_user_agent"`
	// SessionCancelled: the session was cancelled (H-T01s); the record is
	// kept but counts nowhere. Never the professor's reason.
	SessionCancelled bool `json:"session_cancelled"`
}

// Justification is one of the student's absence justifications.
type Justification struct {
	Class        string     `json:"class"`
	SessionAt    *time.Time `json:"session_at"`
	Note         *string    `json:"note"`
	File         *string    `json:"file"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
	DecisionNote *string    `json:"decision_note"`
}

// Attempt is one of the student's attempts at a quiz. Score (in points, of
// MaxPoints) is null until the quiz's grades are published.
type Attempt struct {
	Class       string     `json:"class"`
	Quiz        string     `json:"quiz"`
	AttemptNo   int32      `json:"attempt_no"`
	StartedAt   time.Time  `json:"started_at"`
	SubmittedAt *time.Time `json:"submitted_at"`
	State       string     `json:"state"`
	Score       *float64   `json:"score"`
	MaxPoints   float64    `json:"max_points"`
}

// Answer is one saved answer of an attempt, as the student gave it.
type Answer struct {
	Class     string          `json:"class"`
	Quiz      string          `json:"quiz"`
	AttemptNo int32           `json:"attempt_no"`
	Question  int32           `json:"question"`
	Answer    json.RawMessage `json:"answer"`
	SavedAt   time.Time       `json:"saved_at"`
}

// Grade is a grade entered for the student, or a professor's override, in
// a column whose grades are published: Value in the column's points (of
// MaxPoints; an override of a quiz is on 20), null when excused. Never the
// override's reason.
type Grade struct {
	Class       string     `json:"class"`
	Column      string     `json:"column"`
	Kind        string     `json:"kind"`
	Source      string     `json:"source"`
	Value       *float64   `json:"value"`
	MaxPoints   float64    `json:"max_points"`
	Excused     bool       `json:"excused"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at"`
}

// LabHelp is a help request the student made in a live lab (UX10-T02s):
// the exercise by its place in the lab (0: none named), the note, the
// state and when it was asked, taken and closed.
type LabHelp struct {
	Class        string     `json:"class"`
	Lab          string     `json:"lab"`
	Exercise     int32      `json:"exercise"`
	Note         string     `json:"note"`
	State        string     `json:"state"`
	ClosedReason *string    `json:"closed_reason"`
	AskedAt      time.Time  `json:"asked_at"`
	TakenAt      *time.Time `json:"taken_at"`
	ClosedAt     *time.Time `json:"closed_at"`
}

// LabAnswer is one revision of the student's answer to a lab exercise:
// its text, its files' names, and the professor's mark on that revision
// (ok or redo, with its comment), which the student sees in the app.
type LabAnswer struct {
	Class           string    `json:"class"`
	Lab             string    `json:"lab"`
	Exercise        int32     `json:"exercise"`
	ExerciseTitle   string    `json:"exercise_title"`
	Revision        int32     `json:"revision"`
	Text            string    `json:"text"`
	Files           string    `json:"files"`
	SavedAt         time.Time `json:"saved_at"`
	FeedbackStatus  *string   `json:"feedback_status"`
	FeedbackComment *string   `json:"feedback_comment"`
}

// LabReopen is a lab reopened for the student, until when.
type LabReopen struct {
	Class     string    `json:"class"`
	Lab       string    `json:"lab"`
	Until     time.Time `json:"until"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AnswerGrade is the professor's grade of one of the student's essay or
// code answers, once the quiz is closed for everyone and its grades are
// published, whatever its review mode (the access right): the
// points (of MaxPoints, the question's in that attempt), the comment and,
// with "Montrer la grille", the rubric's detail. Never the grading notes.
type AnswerGrade struct {
	Class     string                  `json:"class"`
	Quiz      string                  `json:"quiz"`
	AttemptNo int32                   `json:"attempt_no"`
	Question  int32                   `json:"question"`
	Points    float64                 `json:"points"`
	MaxPoints float64                 `json:"max_points"`
	Comment   string                  `json:"comment"`
	Rubric    *rubrics.RubricFeedback `json:"rubric"`
}

// AssignmentRevision is one revision of the student's submission to an
// assignment: its text and its files' names (AssignmentFiles has the rest).
type AssignmentRevision struct {
	Class      string    `json:"class"`
	Assignment string    `json:"assignment"`
	Revision   int32     `json:"revision"`
	Text       string    `json:"text"`
	Files      string    `json:"files"`
	SavedAt    time.Time `json:"saved_at"`
}

// AssignmentFile is a file of a revision: its name, type, size in bytes and
// upload time; never its bytes (the student downloads it in the app).
type AssignmentFile struct {
	Class      string     `json:"class"`
	Assignment string     `json:"assignment"`
	Revision   int32      `json:"revision"`
	Position   int32      `json:"position"`
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Size       int64      `json:"size"`
	UploadedAt *time.Time `json:"uploaded_at"`
}

// AssignmentFeedback is the professor's feedback on a published assignment
// grade, as the student's Grades show it: the overall comment and, with
// "Montrer la grille" on a cell that is not overridden, the rubric's
// detail. The grade itself is in Grades.
type AssignmentFeedback struct {
	Class       string                  `json:"class"`
	Assignment  string                  `json:"assignment"`
	Comment     string                  `json:"comment"`
	Rubric      *rubrics.RubricFeedback `json:"rubric"`
	PublishedAt *time.Time              `json:"published_at"`
}

// AssignmentAnnotation is the professor's comment anchored on a page of a
// PDF the student submitted (UX9-T04s), as the student reads it once the
// assignment's grades are published: the revision, the file, the page and
// the anchor in fractions of the page (w and h 0: a point).
type AssignmentAnnotation struct {
	Class      string    `json:"class"`
	Assignment string    `json:"assignment"`
	Revision   int32     `json:"revision"`
	File       string    `json:"file"`
	Page       int32     `json:"page"`
	X          float64   `json:"x"`
	Y          float64   `json:"y"`
	W          float64   `json:"w"`
	H          float64   `json:"h"`
	Text       string    `json:"text"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AssignmentExtension is an assignment extended for the student, until when.
type AssignmentExtension struct {
	Class      string    `json:"class"`
	Assignment string    `json:"assignment"`
	Until      time.Time `json:"until"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Notification is one of the student's notifications (the bell, kept 90
// days): the class's title (empty without a class), the kind, the item's
// title the bell names (empty when none), when written and read. Never the
// payload's ids.
type Notification struct {
	Class     string     `json:"class"`
	Kind      string     `json:"kind"`
	Item      string     `json:"item"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

// NotificationPref is one of the student's email switches as stored; a
// category without a row is its default (off).
type NotificationPref struct {
	Category  string    `json:"category"`
	Email     bool      `json:"email"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AbsenceAlert is an absence alert level (warning or limit) the student
// reached in a class, and when; it holds while the count stays there.
type AbsenceAlert struct {
	Class string    `json:"class"`
	Level string    `json:"level"`
	At    time.Time `json:"at"`
}

// ChatMessage is a chat message the student sent (M8-T06a): the class's
// title, the channel's kind (class or dm), when sent, the body and the
// attached file's name. A deleted message keeps its row with the body and
// file cleared, when and by whom as a kind (author or professor). Never
// another person's message, name or id. A project channel's message
// (PX-T01s, channel "project") names its project, its class empty; a class
// or DM message has an empty project.
type ChatMessage struct {
	Class     string     `json:"class"`
	Project   string     `json:"project"`
	Channel   string     `json:"channel"`
	SentAt    time.Time  `json:"sent_at"`
	Body      string     `json:"body"`
	File      string     `json:"file"`
	DeletedAt *time.Time `json:"deleted_at"`
	DeletedBy string     `json:"deleted_by"`
}

// ChatReaction is an emoji the student reacted to a message with (UX3-T01s):
// the class's title, the channel's kind (class or dm), the emoji, when. Never
// the message, its author or an id (the message is another person's).
// Project is the project's title for a project channel (PX-T01s; none
// today: project messages take no reaction).
type ChatReaction struct {
	Class   string    `json:"class"`
	Project string    `json:"project"`
	Channel string    `json:"channel"`
	Emoji   string    `json:"emoji"`
	At      time.Time `json:"at"`
}

// ItemProgress is a course item the student marked done in a class (M2;
// since M10-T06 it may open a section released after it): the class's and
// the item's current titles, and when. Never an id.
type ItemProgress struct {
	Class  string    `json:"class"`
	Item   string    `json:"item"`
	DoneAt time.Time `json:"done_at"`
}

// Badge is a badge the student earned in a class (M11-T02a): the class's
// current title, the badge's key (engagement.Badges) and when. Never an id.
// Points are derived from the records already in the export, never stored,
// so they are not a list of their own.
type Badge struct {
	Class    string    `json:"class"`
	Badge    string    `json:"badge"`
	EarnedAt time.Time `json:"earned_at"`
}

// Project is a project or internship the student is linked to (M12-T07a).
type Project struct {
	Title       string     `json:"title"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	Supervisor  string     `json:"supervisor"`
	CompanyName string     `json:"company_name"`
	StartsOn    *time.Time `json:"starts_on"`
	EndsOn      *time.Time `json:"ends_on"`
	LinkedAt    time.Time  `json:"linked_at"`
}

// ProjectMeeting is a meeting on a project the student is linked to (M12-T07a).
type ProjectMeeting struct {
	Project     string    `json:"project"`
	Title       string    `json:"title"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Location    string    `json:"location"`
	State       string    `json:"state"`
	Agenda      string    `json:"agenda"`
	Minutes     string    `json:"minutes"`
}

// ProjectReport is a report version on a project the student is linked to
// (M12-T07a): SubmittedByMe flags whether she uploaded this version (never a
// teammate's name or id), with its files' names and supervisor feedback.
type ProjectReport struct {
	Project       string    `json:"project"`
	Revision      int32     `json:"revision"`
	SubmittedByMe bool      `json:"submitted_by_me"`
	Note          string    `json:"note"`
	Files         string    `json:"files"`
	Feedback      string    `json:"feedback"`
	CreatedAt     time.Time `json:"created_at"`
}

// ProjectMilestone is a milestone of a project the student is linked to
// (PX-T01s), as PhdStage for a thesis: never who created it.
type ProjectMilestone struct {
	Project     string     `json:"project"`
	Position    int32      `json:"position"` // 1-based, as in the CSV
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	DueAt       *time.Time `json:"due_at"`
	CompletedAt *time.Time `json:"completed_at"`
}

// Presentation is a presentation the student is assigned to (PR-T01s):
// its date, status and motif, and the names of the files she uploaded
// (never a classmate's name or file).
type Presentation struct {
	Class           string     `json:"class"`
	Title           string     `json:"title"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	DurationMinutes *int16     `json:"duration_minutes"`
	Room            *string    `json:"room"`
	Status          string     `json:"status"`
	Motif           *string    `json:"motif"`
	StatusChangedAt time.Time  `json:"status_changed_at"`
	Files           string     `json:"files"`
}

// PresentationMark is one of her published presentation marks (PR-T01s):
// unpublished marks are not in the export.
type PresentationMark struct {
	Class        string    `json:"class"`
	Presentation string    `json:"presentation"`
	Category     string    `json:"category"`
	Value        float64   `json:"value"`
	MaxPoints    float64   `json:"max_points"`
	PublishedAt  time.Time `json:"published_at"`
}

// SurveyAnswer is one answer of one of her identified survey responses
// (a grid: one per row, Item the row).
type SurveyAnswer struct {
	Class       string    `json:"class"`
	Survey      string    `json:"survey"`
	Response    uuid.UUID `json:"response"`
	SubmittedAt time.Time `json:"submitted_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Question    string    `json:"question"` // the key
	Label       string    `json:"label"`
	Item        string    `json:"item"`
	Value       string    `json:"value"`
	Other       string    `json:"other"`
}

// SurveyParticipation is a survey she answered and how often.
type SurveyParticipation struct {
	Class     string `json:"class"`
	Survey    string `json:"survey"`
	Anonymous bool   `json:"anonymous"`
	Responses int16  `json:"responses"`
}

// SurveyDraft is a draft she saved (the checked answers by key).
type SurveyDraft struct {
	Class     string          `json:"class"`
	Survey    string          `json:"survey"`
	Anonymous bool            `json:"anonymous"`
	UpdatedAt time.Time       `json:"updated_at"`
	Answers   json.RawMessage `json:"answers"`
}

// PhdRecord is a PhD record the student is linked to (M13-T06a): the
// supervisor's and co-supervisors' names, never their ids or emails.
type PhdRecord struct {
	Title          string     `json:"title"`
	Supervisor     string     `json:"supervisor"`
	Cosupervisors  string     `json:"cosupervisors"`
	Laboratory     string     `json:"laboratory"`
	Specialty      string     `json:"specialty"`
	EnrollmentYear int16      `json:"enrollment_year"`
	State          string     `json:"state"`
	StartedOn      *time.Time `json:"started_on"`
	DefendedOn     *time.Time `json:"defended_on"`
	Abstract       string     `json:"abstract"`
	CreatedAt      time.Time  `json:"created_at"`
}

// PhdStage is a thesis stage of one of her PhD records (M13-T06a).
type PhdStage struct {
	Phd         string     `json:"phd"`
	Position    int32      `json:"position"` // 1-based, as in the CSV
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	DueOn       *time.Time `json:"due_on"`
	CompletedAt *time.Time `json:"completed_at"`
}

// PhdYearlyReport is a yearly progress report of one of her PhD records
// (M13-T06a): its files' names (never their bytes or links) and the
// supervisor's review note.
type PhdYearlyReport struct {
	Phd          string     `json:"phd"`
	YearLabel    string     `json:"year_label"`
	Summary      string     `json:"summary"`
	Files        string     `json:"files"`
	State        string     `json:"state"`
	ReviewerNote string     `json:"reviewer_note"`
	ReviewedAt   *time.Time `json:"reviewed_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// PhdDeliverable is a publication or conference entry of one of her PhD
// records (M13-T06a); AddedBy is supervisor or student.
type PhdDeliverable struct {
	Phd       string    `json:"phd"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Venue     string    `json:"venue"`
	Year      *int16    `json:"year"`
	Status    string    `json:"status"`
	DoiOrURL  string    `json:"doi_or_url"`
	Authors   string    `json:"authors"`
	Notes     string    `json:"notes"`
	AddedBy   string    `json:"added_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PhdComment is a comment she wrote on one of her PhD records (M13-T06a):
// the target named by title or academic year, never by id.
type PhdComment struct {
	Phd        string    `json:"phd"`
	TargetKind string    `json:"target_kind"`
	Target     string    `json:"target"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// feedback is the student's view of stored rubric scores over the item's
// snapshot (nil when either is missing or they no longer match).
func feedback(snapshot, scores []byte, itemPoints float64) (*rubrics.RubricFeedback, error) {
	snap, err := rubrics.Decode(snapshot)
	if err != nil {
		return nil, err
	}
	sc, err := rubrics.DecodeScores(scores)
	if err != nil {
		return nil, err
	}
	return rubrics.Feedback(snap, sc, itemPoints), nil
}

// Archive writes the student's export (README.txt, data.json and the CSV
// files) to w, read in the student's own scope (her org, her account, role
// student, read-only), so RLS gives exactly what she would get. No route
// calls it while the export is withdrawn (DR-T03s); the tests do, so every
// later table keeps its place in the export. It checks nothing itself: a
// caller that serves it must authorize the actor (the student herself, or
// the audited admin path) and audit student.data_exported before the
// stream, as the withdrawn handlers did.
func (s *Service) Archive(ctx context.Context, w io.Writer, student, org uuid.UUID) (Export, error) {
	var out Export
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, AccountID: student, Role: db.RoleStudent, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		out, err = s.collect(ctx, tx, student, org)
		return err
	}); err != nil {
		return Export{}, err
	}
	return out, writeZip(w, out)
}

func (s *Service) collect(ctx context.Context, tx pgx.Tx, account, org uuid.UUID) (Export, error) {
	q := dbq.New(tx)
	out := Export{GeneratedAt: s.now().UTC(), Truncated: []string{}}
	acc, err := q.ExportAccount(ctx, dbq.ExportAccountParams{AccountID: account, OrgID: &org})
	if err != nil {
		return out, err
	}
	out.Account = Account{acc.OrgName, acc.Email, acc.EmailVerifiedAt, acc.DisplayName, acc.DisplayNameAr,
		nil, nil, nil, nil, acc.Locale, acc.Theme, acc.Phone,
		acc.PhotoFileID != nil, acc.CreatedAt, acc.LastSeenAt, acc.InstitutionalID, acc.InstitutionalIDConfirmedAt,
		acc.InstitutionalEmail, acc.InstitutionalEmailVerifiedAt, false, nil}
	// The parts as the API answers them: a pair that no longer composes its
	// full name (a row an older binary changed) is null.
	n := names.Stored{Latin: acc.DisplayName, Arabic: acc.DisplayNameAr, First: acc.FirstName, Last: acc.LastName,
		FirstAr: acc.FirstNameAr, LastAr: acc.LastNameAr}.Checked()
	out.Account.FirstName, out.Account.LastName, out.Account.FirstNameAr, out.Account.LastNameAr = n.First, n.Last, n.FirstAr, n.LastAr
	feedAt, err := q.GetCalendarFeed(ctx, account)
	switch {
	case err == nil:
		out.Account.CalendarFeed, out.Account.CalendarFeedCreatedAt = true, &feedAt
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	lim := int32(rowLimit + 1)
	cut := func(name string, n int) bool {
		if n > rowLimit {
			out.Truncated = append(out.Truncated, name)
			return true
		}
		return false
	}

	classes, err := q.ExportClasses(ctx, dbq.ExportClassesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("classes", len(classes)) {
		classes = classes[:rowLimit]
	}
	out.Classes = make([]Class, 0, len(classes))
	for _, c := range classes {
		out.Classes = append(out.Classes, Class{c.Title, c.ProfessorName, c.Status, c.JoinedAt, c.Groups, c.LeaderboardOptin})
	}

	att, err := q.ExportAttendance(ctx, dbq.ExportAttendanceParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("attendance", len(att)) {
		att = att[:rowLimit]
	}
	out.Attendance = make([]Attendance, 0, len(att))
	for _, x := range att {
		out.Attendance = append(out.Attendance, Attendance{x.ClassTitle, x.OpenedAt, x.GroupName, x.Status, x.CheckedInAt, x.Source,
			x.CorrectionReason, x.CheckInIp, x.CheckInUserAgent, x.SessionCancelled})
	}

	js, err := q.ExportJustifications(ctx, dbq.ExportJustificationsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("justifications", len(js)) {
		js = js[:rowLimit]
	}
	out.Justifications = make([]Justification, 0, len(js))
	for _, j := range js {
		out.Justifications = append(out.Justifications, Justification{j.ClassTitle, j.OpenedAt, j.Note, j.FileName, j.Status, j.CreatedAt, j.DecidedAt, j.DecisionNote})
	}

	ats, err := q.ExportAttempts(ctx, dbq.ExportAttemptsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("attempts", len(ats)) {
		ats = ats[:rowLimit]
	}
	out.Attempts = make([]Attempt, 0, len(ats))
	for _, x := range ats {
		row := Attempt{Class: x.ClassTitle, Quiz: x.QuizTitle, AttemptNo: x.AttemptNo, StartedAt: x.StartedAt, SubmittedAt: x.SubmittedAt, State: x.State, MaxPoints: x.MaxPoints}
		if x.Released {
			row.Score = &x.Score
		}
		out.Attempts = append(out.Attempts, row)
	}

	ans, err := q.ExportAnswers(ctx, dbq.ExportAnswersParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("answers", len(ans)) {
		ans = ans[:rowLimit]
	}
	out.Answers = make([]Answer, 0, len(ans))
	for _, x := range ans {
		out.Answers = append(out.Answers, Answer{x.ClassTitle, x.QuizTitle, x.AttemptNo, x.Question, json.RawMessage(x.Answer), x.SavedAt})
	}

	gs, err := q.ExportGrades(ctx, dbq.ExportGradesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("grades", len(gs)) {
		gs = gs[:rowLimit]
	}
	out.Grades = make([]Grade, 0, len(gs))
	for _, x := range gs {
		g := Grade{Class: x.ClassTitle, Column: x.ColumnTitle, Kind: x.Kind, Source: x.Source, MaxPoints: x.MaxPoints, Excused: x.Excused, UpdatedAt: x.UpdatedAt, PublishedAt: x.PublishedAt}
		if !x.Excused {
			g.Value = &x.Value
		}
		out.Grades = append(out.Grades, g)
	}

	las, err := q.ExportLabAnswers(ctx, dbq.ExportLabAnswersParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("lab_answers", len(las)) {
		las = las[:rowLimit]
	}
	out.LabAnswers = make([]LabAnswer, 0, len(las))
	for _, x := range las {
		out.LabAnswers = append(out.LabAnswers, LabAnswer{x.ClassTitle, x.LabTitle, x.Exercise, x.ExerciseTitle, x.Rev, x.TextMd, x.Files, x.CreatedAt, x.FeedbackStatus, x.FeedbackComment})
	}

	lhs, err := q.ExportLabHelp(ctx, dbq.ExportLabHelpParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("lab_help_requests", len(lhs)) {
		lhs = lhs[:rowLimit]
	}
	out.LabHelp = make([]LabHelp, 0, len(lhs))
	for _, x := range lhs {
		out.LabHelp = append(out.LabHelp, LabHelp{x.ClassTitle, x.LabTitle, x.Exercise, x.Note, x.State, x.ClosedReason, x.CreatedAt, x.TakenAt, x.ClosedAt})
	}

	lrs, err := q.ExportLabReopens(ctx, dbq.ExportLabReopensParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("lab_reopens", len(lrs)) {
		lrs = lrs[:rowLimit]
	}
	out.LabReopens = make([]LabReopen, 0, len(lrs))
	for _, x := range lrs {
		out.LabReopens = append(out.LabReopens, LabReopen{x.ClassTitle, x.LabTitle, x.Until, x.UpdatedAt})
	}

	// Essay and code grades (M5-T07a): once the quiz is closed for everyone
	// and published, on the server's clock (capped at the database's).
	ags, err := q.ExportAnswerGrades(ctx, dbq.ExportAnswerGradesParams{OrgID: org, AccountID: account, Now: s.now(), Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("answer_grades", len(ags)) {
		ags = ags[:rowLimit]
	}
	out.AnswerGrades = make([]AnswerGrade, 0, len(ags))
	for _, x := range ags {
		rb, err := feedback(x.Rubric, x.RubricScores, x.MaxPoints)
		if err != nil {
			return out, err
		}
		out.AnswerGrades = append(out.AnswerGrades, AnswerGrade{x.ClassTitle, x.QuizTitle, x.AttemptNo, x.Question, x.Points, x.MaxPoints, x.Comment, rb})
	}

	ars, err := q.ExportAssignmentRevisions(ctx, dbq.ExportAssignmentRevisionsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("assignment_revisions", len(ars)) {
		ars = ars[:rowLimit]
	}
	out.AssignmentRevisions = make([]AssignmentRevision, 0, len(ars))
	for _, x := range ars {
		out.AssignmentRevisions = append(out.AssignmentRevisions, AssignmentRevision{x.ClassTitle, x.AssignmentTitle, x.Rev, x.TextMd, x.Files, x.CreatedAt})
	}

	afs, err := q.ExportAssignmentFiles(ctx, dbq.ExportAssignmentFilesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("assignment_files", len(afs)) {
		afs = afs[:rowLimit]
	}
	out.AssignmentFiles = make([]AssignmentFile, 0, len(afs))
	for _, x := range afs {
		out.AssignmentFiles = append(out.AssignmentFiles, AssignmentFile{x.ClassTitle, x.AssignmentTitle, x.Rev, x.Position, x.Name, x.Mime, x.Size, x.UploadedAt})
	}

	afb, err := q.ExportAssignmentFeedback(ctx, dbq.ExportAssignmentFeedbackParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("assignment_feedback", len(afb)) {
		afb = afb[:rowLimit]
	}
	out.AssignmentFeedback = make([]AssignmentFeedback, 0, len(afb))
	for _, x := range afb {
		rb, err := feedback(x.Rubric, x.RubricScores, x.MaxPoints)
		if err != nil {
			return out, err
		}
		// As the app: no feedback when there is neither a comment nor a detail shown.
		if x.Comment == "" && rb == nil {
			continue
		}
		out.AssignmentFeedback = append(out.AssignmentFeedback, AssignmentFeedback{x.ClassTitle, x.AssignmentTitle, x.Comment, rb, x.PublishedAt})
	}

	aan, err := q.ExportAssignmentAnnotations(ctx, dbq.ExportAssignmentAnnotationsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("assignment_annotations", len(aan)) {
		aan = aan[:rowLimit]
	}
	out.AssignmentAnnotations = make([]AssignmentAnnotation, 0, len(aan))
	for _, x := range aan {
		out.AssignmentAnnotations = append(out.AssignmentAnnotations, AssignmentAnnotation{x.ClassTitle, x.AssignmentTitle, x.Rev, x.FileName, x.Page, x.X, x.Y, x.W, x.H, x.Body, x.CreatedAt, x.UpdatedAt})
	}

	axs, err := q.ExportAssignmentExtensions(ctx, dbq.ExportAssignmentExtensionsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("assignment_extensions", len(axs)) {
		axs = axs[:rowLimit]
	}
	out.AssignmentExtensions = make([]AssignmentExtension, 0, len(axs))
	for _, x := range axs {
		out.AssignmentExtensions = append(out.AssignmentExtensions, AssignmentExtension{x.ClassTitle, x.AssignmentTitle, x.Until, x.UpdatedAt})
	}

	// Notifications, email preferences, absence alerts (M7-T08a).
	ns, err := q.ExportNotifications(ctx, dbq.ExportNotificationsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("notifications", len(ns)) {
		ns = ns[:rowLimit]
	}
	out.Notifications = make([]Notification, 0, len(ns))
	for _, x := range ns {
		out.Notifications = append(out.Notifications, Notification{x.ClassTitle, x.Kind, x.Item, x.CreatedAt, x.ReadAt})
	}

	ps, err := q.ExportNotificationPrefs(ctx, dbq.ExportNotificationPrefsParams{AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("notification_prefs", len(ps)) {
		ps = ps[:rowLimit]
	}
	out.NotificationPrefs = make([]NotificationPref, 0, len(ps))
	for _, x := range ps {
		out.NotificationPrefs = append(out.NotificationPrefs, NotificationPref{x.Category, x.Email, x.UpdatedAt})
	}

	als, err := q.ExportAbsenceAlerts(ctx, dbq.ExportAbsenceAlertsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("absence_alerts", len(als)) {
		als = als[:rowLimit]
	}
	out.AbsenceAlerts = make([]AbsenceAlert, 0, len(als))
	for _, x := range als {
		out.AbsenceAlerts = append(out.AbsenceAlerts, AbsenceAlert{x.ClassTitle, x.Level, x.At})
	}

	// Chat messages (M8-T06a, decision 11): hers only.
	cms, err := q.ExportChatMessages(ctx, dbq.ExportChatMessagesParams{OrgID: org, AccountID: &account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("chat_messages", len(cms)) {
		cms = cms[:rowLimit]
	}
	out.ChatMessages = make([]ChatMessage, 0, len(cms))
	for _, x := range cms {
		out.ChatMessages = append(out.ChatMessages, ChatMessage{x.ClassTitle, x.ProjectTitle, x.ChannelKind, x.CreatedAt, x.Body, x.FileName, x.DeletedAt, x.DeletedBy})
	}

	// Chat reactions (UX3-T01s): hers only; never the message.
	crs, err := q.ExportChatReactions(ctx, dbq.ExportChatReactionsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("chat_reactions", len(crs)) {
		crs = crs[:rowLimit]
	}
	out.ChatReactions = make([]ChatReaction, 0, len(crs))
	for _, x := range crs {
		out.ChatReactions = append(out.ChatReactions, ChatReaction{x.ClassTitle, x.ProjectTitle, x.ChannelKind, x.Emoji, x.CreatedAt})
	}

	// Item progress (M10-T08a): the items she marked done, through a
	// definer (course items are the professor's).
	ips, err := q.ExportItemProgress(ctx, dbq.ExportItemProgressParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("item_progress", len(ips)) {
		ips = ips[:rowLimit]
	}
	out.ItemProgress = make([]ItemProgress, 0, len(ips))
	for _, x := range ips {
		out.ItemProgress = append(out.ItemProgress, ItemProgress{x.ClassTitle, x.ItemTitle, x.DoneAt})
	}

	// Badges (M11-T04a): her own memberships' rows (member_badges_own).
	bs, err := q.ExportBadges(ctx, dbq.ExportBadgesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("badges", len(bs)) {
		bs = bs[:rowLimit]
	}
	out.Badges = make([]Badge, 0, len(bs))
	for _, x := range bs {
		out.Badges = append(out.Badges, Badge{x.ClassTitle, x.Badge, x.EarnedAt})
	}

	// Projects / internships (M12-T07a).
	prs, err := q.ExportProjects(ctx, dbq.ExportProjectsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("projects", len(prs)) {
		prs = prs[:rowLimit]
	}
	out.Projects = make([]Project, 0, len(prs))
	for _, x := range prs {
		out.Projects = append(out.Projects, Project{x.Title, x.Kind, x.State, x.SupervisorName, x.CompanyName, x.StartsOn, x.EndsOn, x.LinkedAt})
	}

	pms, err := q.ExportProjectMeetings(ctx, dbq.ExportProjectMeetingsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("project_meetings", len(pms)) {
		pms = pms[:rowLimit]
	}
	out.ProjectMeetings = make([]ProjectMeeting, 0, len(pms))
	for _, x := range pms {
		out.ProjectMeetings = append(out.ProjectMeetings, ProjectMeeting{x.ProjectTitle, x.MeetingTitle, x.ScheduledAt, x.Location, x.State, x.AgendaMd, x.MinutesMd})
	}

	prps, err := q.ExportProjectReports(ctx, dbq.ExportProjectReportsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("project_reports", len(prps)) {
		prps = prps[:rowLimit]
	}
	out.ProjectReports = make([]ProjectReport, 0, len(prps))
	for _, x := range prps {
		out.ProjectReports = append(out.ProjectReports, ProjectReport{x.ProjectTitle, x.Rev, x.SubmittedByMe, x.NoteMd, x.Files, x.Feedback, x.CreatedAt})
	}

	// Project milestones (PX-T01s): the plan of her linked projects.
	pmls, err := q.ExportProjectMilestones(ctx, dbq.ExportProjectMilestonesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("project_milestones", len(pmls)) {
		pmls = pmls[:rowLimit]
	}
	out.ProjectMilestones = make([]ProjectMilestone, 0, len(pmls))
	for _, x := range pmls {
		out.ProjectMilestones = append(out.ProjectMilestones, ProjectMilestone{x.ProjectTitle, x.Position + 1, x.Title, x.DescriptionMd, x.Status, x.DueAt, x.CompletedAt})
	}

	// Presentations (PR-T01s): those she is assigned to, her published marks.
	prz, err := q.ExportPresentations(ctx, dbq.ExportPresentationsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("presentations", len(prz)) {
		prz = prz[:rowLimit]
	}
	out.Presentations = make([]Presentation, 0, len(prz))
	for _, x := range prz {
		out.Presentations = append(out.Presentations, Presentation{x.ClassTitle, x.Title, x.ScheduledAt, x.DurationMinutes, x.Room, x.Status, x.StatusMotif, x.StatusChangedAt, x.Files})
	}
	pmk, err := q.ExportPresentationMarks(ctx, dbq.ExportPresentationMarksParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("presentation_marks", len(pmk)) {
		pmk = pmk[:rowLimit]
	}
	out.PresentationMarks = make([]PresentationMark, 0, len(pmk))
	for _, x := range pmk {
		out.PresentationMarks = append(out.PresentationMarks, PresentationMark{x.ClassTitle, x.PresentationTitle, x.Category, x.Value, x.MaxPoints, x.PublishedAt})
	}

	// Surveys (SV-T02s).
	sas, err := q.ExportSurveyAnswers(ctx, dbq.ExportSurveyAnswersParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("survey_answers", len(sas)) {
		sas = sas[:rowLimit]
	}
	out.SurveyAnswers = make([]SurveyAnswer, 0, len(sas))
	for _, x := range sas {
		out.SurveyAnswers = append(out.SurveyAnswers, SurveyAnswer{x.ClassTitle, x.SurveyTitle, x.ResponseID, x.SubmittedAt, x.UpdatedAt,
			x.Key, x.Label, x.Item, x.Value, x.Other})
	}
	sps, err := q.ExportSurveyParticipation(ctx, dbq.ExportSurveyParticipationParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("survey_participation", len(sps)) {
		sps = sps[:rowLimit]
	}
	out.SurveyParticipation = make([]SurveyParticipation, 0, len(sps))
	for _, x := range sps {
		out.SurveyParticipation = append(out.SurveyParticipation, SurveyParticipation{x.ClassTitle, x.SurveyTitle, x.Anonymous, x.SubmittedCount})
	}
	sds, err := q.ExportSurveyDrafts(ctx, dbq.ExportSurveyDraftsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("survey_drafts", len(sds)) {
		sds = sds[:rowLimit]
	}
	out.SurveyDrafts = make([]SurveyDraft, 0, len(sds))
	for _, x := range sds {
		out.SurveyDrafts = append(out.SurveyDrafts, SurveyDraft{x.ClassTitle, x.SurveyTitle, x.Anonymous, x.UpdatedAt, json.RawMessage(x.Answers)})
	}

	// PhD supervision (M13-T06a): her records (student_id) and what hangs
	// on them; only the comments she wrote.
	phs, err := q.ExportPhdRecords(ctx, dbq.ExportPhdRecordsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("phd_records", len(phs)) {
		phs = phs[:rowLimit]
	}
	out.PhdRecords = make([]PhdRecord, 0, len(phs))
	for _, x := range phs {
		out.PhdRecords = append(out.PhdRecords, PhdRecord{x.Title, x.SupervisorName, x.Cosupervisors, x.Laboratory, x.Specialty,
			x.EnrollmentYear, x.State, x.StartedOn, x.DefendedOn, x.AbstractMd, x.CreatedAt})
	}

	pss, err := q.ExportPhdStages(ctx, dbq.ExportPhdStagesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("phd_stages", len(pss)) {
		pss = pss[:rowLimit]
	}
	out.PhdStages = make([]PhdStage, 0, len(pss))
	for _, x := range pss {
		out.PhdStages = append(out.PhdStages, PhdStage{x.PhdTitle, x.Position + 1, x.Title, x.DescriptionMd, x.Status, x.DueOn, x.CompletedAt})
	}

	pys, err := q.ExportPhdYearlyReports(ctx, dbq.ExportPhdYearlyReportsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("phd_yearly_reports", len(pys)) {
		pys = pys[:rowLimit]
	}
	out.PhdYearlyReports = make([]PhdYearlyReport, 0, len(pys))
	for _, x := range pys {
		out.PhdYearlyReports = append(out.PhdYearlyReports, PhdYearlyReport{x.PhdTitle, x.YearLabel, x.SummaryMd, x.Files, x.State,
			x.ReviewerNoteMd, x.ReviewedAt, x.CreatedAt, x.UpdatedAt})
	}

	pds, err := q.ExportPhdDeliverables(ctx, dbq.ExportPhdDeliverablesParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("phd_deliverables", len(pds)) {
		pds = pds[:rowLimit]
	}
	out.PhdDeliverables = make([]PhdDeliverable, 0, len(pds))
	for _, x := range pds {
		out.PhdDeliverables = append(out.PhdDeliverables, PhdDeliverable{x.PhdTitle, x.Kind, x.Title, x.Venue, x.Year, x.Status,
			x.DoiOrUrl, x.AuthorsText, x.NotesMd, x.CreatedByRole, x.CreatedAt, x.UpdatedAt})
	}

	pcs, err := q.ExportPhdComments(ctx, dbq.ExportPhdCommentsParams{OrgID: org, AccountID: account, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("phd_comments", len(pcs)) {
		pcs = pcs[:rowLimit]
	}
	out.PhdComments = make([]PhdComment, 0, len(pcs))
	for _, x := range pcs {
		out.PhdComments = append(out.PhdComments, PhdComment{x.PhdTitle, x.TargetKind, x.Target, x.BodyMd, x.CreatedAt})
	}

	return out, nil
}

// num writes a number as the app shows it (no exponent, no trailing zeros).
func num(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

// cell keeps free text from starting a spreadsheet formula (M1-T19 lesson).
func cell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return cell(*p)
}

func at(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func dateStr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

const readme = `Kourassa — export de vos données / تصدير بياناتك

data.json : vos données dans cet établissement : compte et profil (dont
l’existence de votre abonnement au calendrier, sans son adresse),
classes, présences, justificatifs ; quiz : tentatives, vos réponses
(rédigées et code compris), scores ; notes publiées ; TP : vos réponses
avec leurs versions, les retours de l’enseignant, les réouvertures ;
devoirs : vos rendus avec leurs versions, leurs fichiers (nom, type, taille,
date ; pas leur contenu : téléchargez-les dans l’application), les
commentaires de l’enseignant, les prolongations ; vos notifications
(classe, type, élément, dates d’envoi et de lecture ; gardées 90 jours),
vos choix d’e-mails par catégorie (une catégorie absente est désactivée,
le choix par défaut), les alertes d’absences atteintes et vos messages de
discussion (les vôtres seulement : classe ou projet, canal « class »,
message privé « dm » ou discussion de projet « project », date, texte, nom du fichier joint ; un message supprimé y figure
sans son texte ni son fichier, avec la date et l’auteur de la suppression,
« author » vous-même ou « professor » l’enseignant), les émojis dont vous avez réagi à des messages (classe ou projet, canal, émoji, date ; jamais le message) et les éléments de
cours que vous avez marqués comme terminés (classe, élément, date), vos
badges (classe, badge, date) et, par classe, votre choix de figurer au
classement (leaderboard_optin) ; projets et stages : projets auxquels vous
êtes rattaché, jalons (titre, description, état, échéance, date de fin),
réunions (ordre du jour et compte rendu), versions de
rapports (fichiers et retours de l’encadrant) ; exposés : ceux qui vous
sont attribués (date, salle, état et motif, noms des fichiers que vous avez
déposés) et vos notes d’exposé publiées ; doctorat : vos dossiers de
thèse (encadrant et co-encadrants nommés), étapes, rapports annuels
d’avancement (noms des fichiers, pas leur contenu, et avis de l’encadrant),
publications et conférences, et les commentaires que vous avez écrits. Les points ne sont pas stockés : ils se
calculent à partir des présences, quiz et rendus ci-dessus. Les
fichiers CSV en reprennent les listes (UTF-8, séparateur virgule). Les
dates sont en UTC (ISO 8601).

Une note, un score ou le commentaire d’un devoir n’y figure qu’une fois
publié par l’enseignant. La note et le commentaire d’une réponse rédigée
ou de code y figurent une fois les notes du quiz publiées et le quiz fermé
pour tous. Le détail de la grille (critères, niveaux, commentaires) n’y est
que si l’enseignant le montre (« Montrer la grille »).

data.json: بياناتك في هذه المؤسسة: الحساب والملف الشخصي (بما فيه وجود اشتراكك في التقويم، دون عنوانه)، الأقسام، الحضور، المبررات؛ الاختبارات: المحاولات وإجاباتك (بما فيها الإجابات المحررة والشيفرة) والنتائج؛ النقط المنشورة؛ الأعمال التطبيقية: إجاباتك بنسخها وملاحظات الأستاذ وإعادات الفتح؛ الفروض: ما سلمته بنسخه وملفاته (الاسم والنوع والحجم والتاريخ، دون المحتوى: حمّلها من التطبيق) وتعليقات الأستاذ والتمديدات؛ إشعاراتك (القسم والنوع والعنصر وتاريخا الإرسال والقراءة؛ تُحفظ 90 يومًا)، واختياراتك للبريد الإلكتروني حسب الفئة (الفئة غير المذكورة معطلة، وهو الاختيار الافتراضي)، وتنبيهات الغياب التي بلغتها، ورسائلك في المحادثة (رسائلك أنت فقط: القسم أو المشروع، والقناة «class» أو الرسالة الخاصة «dm» أو محادثة المشروع «project»، والتاريخ، والنص، واسم الملف المرفق؛ الرسالة المحذوفة تظهر دون نصها ولا ملفها، مع تاريخ الحذف ومن حذفها: «author» أنت أو «professor» الأستاذ)، والرموز التعبيرية التي تفاعلت بها مع الرسائل (القسم أو المشروع والقناة والرمز والتاريخ؛ دون الرسالة)، وعناصر الدروس التي أشرت إلى إتمامها (القسم والعنصر والتاريخ)، وشاراتك (القسم والشارة والتاريخ)، واختيارك الظهور في الترتيب لكل قسم (leaderboard_optin)؛ المشاريع والتداريب: المشاريع المرتبط بها، والمراحل الرئيسية (العنوان والوصف والحالة والأجل وتاريخ الإنجاز)، والاجتماعات (جدول الأعمال والمحضر)، ونسخ التقارير (الملفات وملاحظات المشرف)؛ العروض: المسندة إليك (التاريخ والقاعة والحالة والسبب وأسماء الملفات التي رفعتها) ونقط عروضك المنشورة؛ الدكتوراه: ملفات أطروحتك (مع اسم المشرف والمشرفين المشاركين)، والمراحل، والتقارير السنوية للتقدم (أسماء الملفات دون محتواها، ورأي المشرف)، والمنشورات والمؤتمرات، والتعليقات التي كتبتها. النقاط لا تُخزَّن: تُحسب من الحضور والاختبارات والتسليمات المذكورة أعلاه. ملفات CSV تتضمن القوائم نفسها (UTF-8). التواريخ بتوقيت UTC.

لا تظهر النقطة أو النتيجة أو تعليق الأستاذ على الفرض إلا بعد نشرها. تظهر نقطة الإجابة المحررة أو الشيفرة وتعليقها بعد نشر نقط الاختبار وإغلاقه للجميع. لا يظهر تفصيل شبكة التقييم (المعايير والمستويات والتعليقات) إلا إذا أظهره الأستاذ.
`

// writeZip writes the archive: README.txt, data.json and the CSV files.
func writeZip(w io.Writer, e Export) error {
	z := zip.NewWriter(w)
	file := func(name string) (*csv.Writer, error) {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: e.GeneratedAt})
		if err != nil {
			return nil, err
		}
		// A BOM so spreadsheets read the UTF-8 (Arabic names) right.
		if _, err := f.Write([]byte("\xef\xbb\xbf")); err != nil {
			return nil, err
		}
		return csv.NewWriter(f), nil
	}
	table := func(name string, header []string, rows [][]string) error {
		c, err := file(name)
		if err != nil {
			return err
		}
		if err := c.Write(header); err != nil {
			return err
		}
		if err := c.WriteAll(rows); err != nil {
			return err
		}
		return c.Error()
	}

	f, err := z.CreateHeader(&zip.FileHeader{Name: "README.txt", Method: zip.Deflate, Modified: e.GeneratedAt})
	if err != nil {
		return err
	}
	if _, err := f.Write([]byte(readme)); err != nil {
		return err
	}
	f, err = z.CreateHeader(&zip.FileHeader{Name: "data.json", Method: zip.Deflate, Modified: e.GeneratedAt})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e); err != nil {
		return err
	}

	ac := e.Account
	if err := table("account.csv", []string{"field", "value"}, [][]string{
		{"organization", cell(ac.Organization)}, {"email", cell(ac.Email)}, {"email_verified_at", at(ac.EmailVerifiedAt)},
		{"display_name", cell(ac.DisplayName)}, {"display_name_ar", str(ac.DisplayNameAr)},
		{"first_name", str(ac.FirstName)}, {"last_name", str(ac.LastName)}, {"first_name_ar", str(ac.FirstNameAr)}, {"last_name_ar", str(ac.LastNameAr)}, {"locale", ac.Locale}, {"theme", ac.Theme}, {"phone", str(ac.Phone)},
		{"has_photo", strconv.FormatBool(ac.HasPhoto)}, {"created_at", at(&ac.CreatedAt)}, {"last_seen_at", at(ac.LastSeenAt)},
		{"institutional_id", str(ac.InstitutionalID)}, {"institutional_id_confirmed_at", at(ac.InstitutionalIDConfirmedAt)},
		{"institutional_email", str(ac.InstitutionalEmail)}, {"institutional_email_verified_at", at(ac.InstitutionalEmailVerifiedAt)},
		{"calendar_feed", strconv.FormatBool(ac.CalendarFeed)}, {"calendar_feed_created_at", at(ac.CalendarFeedCreatedAt)},
	}); err != nil {
		return err
	}
	rows := make([][]string, 0, len(e.Classes))
	for _, c := range e.Classes {
		rows = append(rows, []string{cell(c.Title), cell(c.Professor), c.Status, at(&c.JoinedAt), cell(c.Groups), strconv.FormatBool(c.LeaderboardOptin)})
	}
	if err := table("classes.csv", []string{"class", "professor", "status", "joined_at", "groups", "leaderboard_optin"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Attendance))
	for _, x := range e.Attendance {
		rows = append(rows, []string{cell(x.Class), at(x.SessionAt), cell(x.Group), x.Status, at(x.CheckedInAt), x.Source,
			str(x.CorrectionReason), x.CheckInIP, str(x.CheckInUserAgent), strconv.FormatBool(x.SessionCancelled)})
	}
	if err := table("attendance.csv", []string{"class", "session_at", "group", "status", "checked_in_at", "source", "correction_reason", "check_in_ip", "check_in_user_agent", "session_cancelled"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Justifications))
	for _, j := range e.Justifications {
		rows = append(rows, []string{cell(j.Class), at(j.SessionAt), str(j.Note), str(j.File), j.Status, at(&j.CreatedAt), at(j.DecidedAt), str(j.DecisionNote)})
	}
	if err := table("justifications.csv", []string{"class", "session_at", "note", "file", "status", "created_at", "decided_at", "decision_note"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Attempts))
	for _, x := range e.Attempts {
		rows = append(rows, []string{cell(x.Class), cell(x.Quiz), strconv.Itoa(int(x.AttemptNo)), at(&x.StartedAt), at(x.SubmittedAt), x.State, num(x.Score), num(&x.MaxPoints)})
	}
	if err := table("attempts.csv", []string{"class", "quiz", "attempt_no", "started_at", "submitted_at", "state", "score", "max_points"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Answers))
	for _, x := range e.Answers {
		rows = append(rows, []string{cell(x.Class), cell(x.Quiz), strconv.Itoa(int(x.AttemptNo)), strconv.Itoa(int(x.Question)), cell(string(x.Answer)), at(&x.SavedAt)})
	}
	if err := table("answers.csv", []string{"class", "quiz", "attempt_no", "question", "answer", "saved_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Grades))
	for _, x := range e.Grades {
		rows = append(rows, []string{cell(x.Class), cell(x.Column), x.Kind, x.Source, num(x.Value), num(&x.MaxPoints), strconv.FormatBool(x.Excused), at(&x.UpdatedAt), at(x.PublishedAt)})
	}
	if err := table("grades.csv", []string{"class", "column", "kind", "source", "value", "max_points", "excused", "updated_at", "published_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.LabAnswers))
	for _, x := range e.LabAnswers {
		rows = append(rows, []string{cell(x.Class), cell(x.Lab), strconv.Itoa(int(x.Exercise)), cell(x.ExerciseTitle), strconv.Itoa(int(x.Revision)),
			cell(x.Text), cell(x.Files), at(&x.SavedAt), str(x.FeedbackStatus), str(x.FeedbackComment)})
	}
	if err := table("lab_answers.csv", []string{"class", "lab", "exercise", "exercise_title", "revision", "text", "files", "saved_at", "feedback", "feedback_comment"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.LabHelp))
	for _, x := range e.LabHelp {
		rows = append(rows, []string{cell(x.Class), cell(x.Lab), strconv.Itoa(int(x.Exercise)), cell(x.Note), x.State, str(x.ClosedReason),
			at(&x.AskedAt), at(x.TakenAt), at(x.ClosedAt)})
	}
	if err := table("lab_help_requests.csv", []string{"class", "lab", "exercise", "note", "state", "closed_reason", "asked_at", "taken_at", "closed_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.LabReopens))
	for _, x := range e.LabReopens {
		rows = append(rows, []string{cell(x.Class), cell(x.Lab), at(&x.Until), at(&x.UpdatedAt)})
	}
	if err := table("lab_reopens.csv", []string{"class", "lab", "until", "updated_at"}, rows); err != nil {
		return err
	}
	// The rubric's detail of an essay or code grade and of an assignment's
	// feedback, one row per criterion (rubric_detail.csv).
	var detail [][]string
	addDetail := func(source, class, item, attemptNo, question string, rb *rubrics.RubricFeedback) {
		if rb == nil {
			return
		}
		for _, c := range rb.Criteria {
			detail = append(detail, []string{source, cell(class), cell(item), attemptNo, question, cell(rb.Title), cell(c.Title), cell(c.Level),
				num(&c.Points), num(&c.MaxPoints), cell(c.Comment), num(&rb.Total), strconv.FormatBool(rb.Capped)})
		}
	}
	rows = make([][]string, 0, len(e.AnswerGrades))
	for _, x := range e.AnswerGrades {
		no, qn := strconv.Itoa(int(x.AttemptNo)), strconv.Itoa(int(x.Question))
		rows = append(rows, []string{cell(x.Class), cell(x.Quiz), no, qn, num(&x.Points), num(&x.MaxPoints), cell(x.Comment)})
		addDetail("quiz", x.Class, x.Quiz, no, qn, x.Rubric)
	}
	if err := table("answer_grades.csv", []string{"class", "quiz", "attempt_no", "question", "points", "max_points", "comment"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AssignmentRevisions))
	for _, x := range e.AssignmentRevisions {
		rows = append(rows, []string{cell(x.Class), cell(x.Assignment), strconv.Itoa(int(x.Revision)), cell(x.Text), cell(x.Files), at(&x.SavedAt)})
	}
	if err := table("assignment_submissions.csv", []string{"class", "assignment", "revision", "text", "files", "saved_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AssignmentFiles))
	for _, x := range e.AssignmentFiles {
		rows = append(rows, []string{cell(x.Class), cell(x.Assignment), strconv.Itoa(int(x.Revision)), strconv.Itoa(int(x.Position)), cell(x.Name), cell(x.Type),
			strconv.FormatInt(x.Size, 10), at(x.UploadedAt)})
	}
	if err := table("assignment_files.csv", []string{"class", "assignment", "revision", "position", "name", "type", "size", "uploaded_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AssignmentFeedback))
	for _, x := range e.AssignmentFeedback {
		rows = append(rows, []string{cell(x.Class), cell(x.Assignment), cell(x.Comment), at(x.PublishedAt)})
		addDetail("assignment", x.Class, x.Assignment, "", "", x.Rubric)
	}
	if err := table("assignment_feedback.csv", []string{"class", "assignment", "comment", "published_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AssignmentAnnotations))
	for _, x := range e.AssignmentAnnotations {
		f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
		rows = append(rows, []string{cell(x.Class), cell(x.Assignment), strconv.Itoa(int(x.Revision)), cell(x.File), strconv.Itoa(int(x.Page)),
			f(x.X), f(x.Y), f(x.W), f(x.H), cell(x.Text), at(&x.CreatedAt), at(&x.UpdatedAt)})
	}
	if err := table("assignment_annotations.csv", []string{"class", "assignment", "revision", "file", "page", "x", "y", "w", "h", "text", "created_at", "updated_at"}, rows); err != nil {
		return err
	}
	if err := table("rubric_detail.csv", []string{"source", "class", "item", "attempt_no", "question", "rubric", "criterion", "level", "points", "max_points", "comment", "total", "capped"}, detail); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AssignmentExtensions))
	for _, x := range e.AssignmentExtensions {
		rows = append(rows, []string{cell(x.Class), cell(x.Assignment), at(&x.Until), at(&x.UpdatedAt)})
	}
	if err := table("assignment_extensions.csv", []string{"class", "assignment", "until", "updated_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Notifications))
	for _, x := range e.Notifications {
		rows = append(rows, []string{cell(x.Class), cell(x.Kind), cell(x.Item), at(&x.CreatedAt), at(x.ReadAt)})
	}
	if err := table("notifications.csv", []string{"class", "kind", "item", "created_at", "read_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.NotificationPrefs))
	for _, x := range e.NotificationPrefs {
		rows = append(rows, []string{cell(x.Category), strconv.FormatBool(x.Email), at(&x.UpdatedAt)})
	}
	if err := table("notification_prefs.csv", []string{"category", "email", "updated_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.AbsenceAlerts))
	for _, x := range e.AbsenceAlerts {
		rows = append(rows, []string{cell(x.Class), cell(x.Level), at(&x.At)})
	}
	if err := table("absence_alerts.csv", []string{"class", "level", "reached_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ChatMessages))
	for _, x := range e.ChatMessages {
		rows = append(rows, []string{cell(x.Class), cell(x.Project), x.Channel, at(&x.SentAt), cell(x.Body), cell(x.File), at(x.DeletedAt), x.DeletedBy})
	}
	if err := table("chat_messages.csv", []string{"class", "project", "channel", "sent_at", "body", "file", "deleted_at", "deleted_by"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ChatReactions))
	for _, x := range e.ChatReactions {
		rows = append(rows, []string{cell(x.Class), cell(x.Project), x.Channel, x.Emoji, at(&x.At)})
	}
	if err := table("chat_reactions.csv", []string{"class", "project", "channel", "emoji", "reacted_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ItemProgress))
	for _, x := range e.ItemProgress {
		rows = append(rows, []string{cell(x.Class), cell(x.Item), at(&x.DoneAt)})
	}
	if err := table("item_progress.csv", []string{"class", "item", "done_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Badges))
	for _, x := range e.Badges {
		rows = append(rows, []string{cell(x.Class), x.Badge, at(&x.EarnedAt)})
	}
	if err := table("badges.csv", []string{"class", "badge", "earned_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Projects))
	for _, x := range e.Projects {
		rows = append(rows, []string{cell(x.Title), x.Kind, x.State, cell(x.Supervisor), cell(x.CompanyName), dateStr(x.StartsOn), dateStr(x.EndsOn), at(&x.LinkedAt)})
	}
	if err := table("projects.csv", []string{"project", "kind", "state", "supervisor", "company_name", "starts_on", "ends_on", "linked_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ProjectMeetings))
	for _, x := range e.ProjectMeetings {
		rows = append(rows, []string{cell(x.Project), cell(x.Title), at(&x.ScheduledAt), cell(x.Location), x.State, cell(x.Agenda), cell(x.Minutes)})
	}
	if err := table("project_meetings.csv", []string{"project", "title", "scheduled_at", "location", "state", "agenda", "minutes"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ProjectReports))
	for _, x := range e.ProjectReports {
		rows = append(rows, []string{cell(x.Project), strconv.Itoa(int(x.Revision)), strconv.FormatBool(x.SubmittedByMe), cell(x.Note), cell(x.Files), cell(x.Feedback), at(&x.CreatedAt)})
	}
	if err := table("project_reports.csv", []string{"project", "revision", "submitted_by_me", "note", "files", "feedback", "created_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.ProjectMilestones))
	for _, x := range e.ProjectMilestones {
		rows = append(rows, []string{cell(x.Project), strconv.Itoa(int(x.Position)), cell(x.Title), cell(x.Description), x.Status, at(x.DueAt), at(x.CompletedAt)})
	}
	if err := table("project_milestones.csv", []string{"project", "position", "title", "description", "status", "due_at", "completed_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Presentations))
	for _, x := range e.Presentations {
		d := ""
		if x.DurationMinutes != nil {
			d = strconv.Itoa(int(*x.DurationMinutes))
		}
		rows = append(rows, []string{cell(x.Class), cell(x.Title), at(x.ScheduledAt), d, str(x.Room), x.Status, str(x.Motif), at(&x.StatusChangedAt), cell(x.Files)})
	}
	if err := table("presentations.csv", []string{"class", "title", "scheduled_at", "duration_minutes", "room", "status", "motif", "status_changed_at", "files"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PresentationMarks))
	for _, x := range e.PresentationMarks {
		rows = append(rows, []string{cell(x.Class), cell(x.Presentation), cell(x.Category), num(&x.Value), num(&x.MaxPoints), at(&x.PublishedAt)})
	}
	if err := table("presentation_marks.csv", []string{"class", "presentation", "category", "value", "max_points", "published_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.SurveyAnswers))
	for _, x := range e.SurveyAnswers {
		rows = append(rows, []string{cell(x.Class), cell(x.Survey), x.Response.String(), at(&x.SubmittedAt), at(&x.UpdatedAt), cell(x.Question), cell(x.Label),
			cell(x.Item), cell(x.Value), cell(x.Other)})
	}
	if err := table("survey_answers.csv", []string{"class", "survey", "response", "submitted_at", "updated_at", "question", "label", "item", "value", "other"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.SurveyParticipation))
	for _, x := range e.SurveyParticipation {
		rows = append(rows, []string{cell(x.Class), cell(x.Survey), strconv.FormatBool(x.Anonymous), strconv.Itoa(int(x.Responses))})
	}
	if err := table("survey_participation.csv", []string{"class", "survey", "anonymous", "responses"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.SurveyDrafts))
	for _, x := range e.SurveyDrafts {
		rows = append(rows, []string{cell(x.Class), cell(x.Survey), strconv.FormatBool(x.Anonymous), at(&x.UpdatedAt), cell(string(x.Answers))})
	}
	if err := table("survey_drafts.csv", []string{"class", "survey", "anonymous", "updated_at", "answers"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PhdRecords))
	for _, x := range e.PhdRecords {
		rows = append(rows, []string{cell(x.Title), cell(x.Supervisor), cell(x.Cosupervisors), cell(x.Laboratory), cell(x.Specialty),
			strconv.Itoa(int(x.EnrollmentYear)), x.State, dateStr(x.StartedOn), dateStr(x.DefendedOn), cell(x.Abstract), at(&x.CreatedAt)})
	}
	if err := table("phd_records.csv", []string{"title", "supervisor", "cosupervisors", "laboratory", "specialty", "enrollment_year", "state", "started_on", "defended_on", "abstract", "created_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PhdStages))
	for _, x := range e.PhdStages {
		rows = append(rows, []string{cell(x.Phd), strconv.Itoa(int(x.Position)), cell(x.Title), cell(x.Description), x.Status, dateStr(x.DueOn), at(x.CompletedAt)})
	}
	if err := table("phd_stages.csv", []string{"phd", "position", "title", "description", "status", "due_on", "completed_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PhdYearlyReports))
	for _, x := range e.PhdYearlyReports {
		rows = append(rows, []string{cell(x.Phd), x.YearLabel, cell(x.Summary), cell(x.Files), x.State, cell(x.ReviewerNote), at(x.ReviewedAt), at(&x.CreatedAt), at(&x.UpdatedAt)})
	}
	if err := table("phd_yearly_reports.csv", []string{"phd", "year", "summary", "files", "state", "reviewer_note", "reviewed_at", "created_at", "updated_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PhdDeliverables))
	for _, x := range e.PhdDeliverables {
		year := ""
		if x.Year != nil {
			year = strconv.Itoa(int(*x.Year))
		}
		rows = append(rows, []string{cell(x.Phd), x.Kind, cell(x.Title), cell(x.Venue), year, x.Status, cell(x.DoiOrURL), cell(x.Authors), cell(x.Notes), x.AddedBy, at(&x.CreatedAt), at(&x.UpdatedAt)})
	}
	if err := table("phd_deliverables.csv", []string{"phd", "kind", "title", "venue", "year", "status", "doi_or_url", "authors", "notes", "added_by", "created_at", "updated_at"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.PhdComments))
	for _, x := range e.PhdComments {
		rows = append(rows, []string{cell(x.Phd), x.TargetKind, cell(x.Target), cell(x.Body), at(&x.CreatedAt)})
	}
	if err := table("phd_comments.csv", []string{"phd", "target_kind", "target", "comment", "created_at"}, rows); err != nil {
		return err
	}
	return z.Close()
}
