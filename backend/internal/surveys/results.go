package surveys

// The professor's results (SV-T02s): per-question summaries, the response
// list, a single response and who answered, each with the same filters
// (source, group, dates). Anonymity: an anonymous response (an anonymous
// survey's class response, every public response) carries no member, and
// the anonymous responses of a filtered set are left out of every summary
// and list until there are at least MinAnonymousResults of them, so a
// professor never reads the answers of one or two known respondents.
// Spec: docs/specs/surveys.md (§2 Results, §5 Anonymity).

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MinAnonymousResults is the fewest anonymous responses a filtered set
	// shows: below it, its anonymous responses are left out of the
	// summaries, the response list and the single response (counted as
	// withheld). Five is the usual floor of course evaluations: with fewer,
	// a professor who knows who answered (the respondents list) could tie
	// an answer to a student.
	MinAnonymousResults = 5
	// maxTexts is the number of latest text answers a summary shows, each
	// cut to 500 characters.
	maxTexts = 20
	// pageDefault and pageMax bound a page of the response list; maxOffset
	// its offset (7,000 responses at most: 2,000 class and 5,000 public).
	pageDefault = 50
	pageMax     = 100
	maxOffset   = 7000
	dayLayout   = "2006-01-02"
)

// minAnonymous is the survey's floor: MinAnonymousResults for a class
// survey, whose respondents list names the students who answered; 1 for a
// global survey (sondage), where the owner chose to read every answer as
// it comes (owner's request 2026-12-12) and no class list ties an answer
// to a student.
func minAnonymous(sv dbq.Survey) int64 {
	if sv.ClassID == nil {
		return 1
	}
	return MinAnonymousResults
}

// Filters are the results' filters, as given.
type Filters struct {
	Source string     `json:"source"` // "", class or public
	Group  *uuid.UUID `json:"group"`
	From   string     `json:"from"` // YYYY-MM-DD, the org's day, inclusive
	To     string     `json:"to"`   // YYYY-MM-DD, inclusive
}

// filter is a checked Filters for the queries.
type filter struct {
	Filters
	from, to *time.Time
	anon     bool
}

// ResultCounts are a filtered set's counts.
type ResultCounts struct {
	// Responses are the responses the summaries and the list read.
	Responses int64 `json:"responses"`
	// Class, Public and Anonymous count the whole filtered set.
	Class     int64 `json:"class"`
	Public    int64 `json:"public"`
	Anonymous int64 `json:"anonymous"`
	// Withheld are the anonymous responses left out (fewer than
	// MinAnonymousResults).
	Withheld int64 `json:"withheld"`
	// Targeted are the class's active students the survey targets,
	// Respondents those of them who answered, Rate the share (null with no
	// target, a public survey).
	Targeted    int64    `json:"targeted"`
	Respondents int64    `json:"respondents"`
	Rate        *float64 `json:"rate"`
}

// Results answers GET …/{sid}/results.
type Results struct {
	SurveyID     uuid.UUID        `json:"survey_id"`
	Anonymous    bool             `json:"anonymous"`
	Access       string           `json:"access"`
	State        string           `json:"state"`
	Timezone     string           `json:"timezone"`
	Filters      Filters          `json:"filters"`
	MinAnonymous int              `json:"min_anonymous"`
	Counts       ResultCounts     `json:"counts"`
	Questions    []QuestionResult `json:"questions"`
}

// OptionCount is how often a value was chosen; Percent is of the answers
// to the question (or grid row), one decimal.
type OptionCount struct {
	Value   string  `json:"value"`
	Label   string  `json:"label"`
	Count   int64   `json:"count"`
	Percent float64 `json:"percent"`
}

// RowResult is a grid row's counts.
type RowResult struct {
	Value    string        `json:"value"`
	Label    string        `json:"label"`
	Answered int64         `json:"answered"`
	Options  []OptionCount `json:"options"`
}

// NumberStats summarise a number, slider or rating (Min and Max exact).
type NumberStats struct {
	Count  int64   `json:"count"`
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	Min    string  `json:"min"`
	Max    string  `json:"max"`
}

// Range is the earliest and latest date, time or date-time.
type Range struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

// RankItem is a ranking item's mean place (1 first) and how often first.
type RankItem struct {
	Value        string  `json:"value"`
	Label        string  `json:"label"`
	MeanPosition float64 `json:"mean_position"`
	First        int64   `json:"first"`
}

// QuestionResult is one question's summary; the fields its type uses are set.
type QuestionResult struct {
	Key      string        `json:"key"`
	Type     string        `json:"type"`
	Label    string        `json:"label"`
	Answered int64         `json:"answered"`
	Options  []OptionCount `json:"options,omitempty"`
	Other    *int64        `json:"other,omitempty"`
	Rows     []RowResult   `json:"rows,omitempty"`
	Numbers  *NumberStats  `json:"numbers,omitempty"`
	Range    *Range        `json:"range,omitempty"`
	Ranking  []RankItem    `json:"ranking,omitempty"`
	// Texts are the latest text answers (and "other" texts), newest first.
	Texts []string `json:"texts,omitempty"`
}

// ResponseMember names an identified response's student.
type ResponseMember struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ResponseView is a response as the professor reads it. Member is null for
// an anonymous response, whose times are kept to the day.
type ResponseView struct {
	ID          uuid.UUID                  `json:"id"`
	Source      string                     `json:"source"`
	Member      *ResponseMember            `json:"member"`
	SubmittedAt time.Time                  `json:"submitted_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`
	Answers     map[string]json.RawMessage `json:"answers"`
}

// Respondent is a targeted student and how often they answered (never what).
type Respondent struct {
	MemberID       uuid.UUID `json:"member_id"`
	Name           string    `json:"name"`
	Status         string    `json:"status"`
	SubmittedCount int16     `json:"submitted_count"`
}

// parseFilters reads the query's filters: source (class, public), group
// (one of the class's), from and to (the org's days, inclusive). 400
// invalid_filter, unknown_group.
func parseFilters(ctx context.Context, r *http.Request, q *dbq.Queries, c holder, loc *time.Location) (filter, error) {
	v := r.URL.Query()
	f := filter{Filters: Filters{Source: v.Get("source"), From: v.Get("from"), To: v.Get("to")}}
	if f.Source != "" && f.Source != SourceClass && f.Source != SourcePublic {
		return f, httpx.BadRequest("invalid_filter", "source: class or public")
	}
	if g := v.Get("group"); g != "" {
		if c.global() {
			return f, httpx.BadRequest("invalid_filter", "group: not on a global survey")
		}
		id, err := uuid.Parse(g)
		if err != nil {
			return f, httpx.BadRequest("invalid_filter", "group: a group id")
		}
		n, err := q.CountClassGroupsIn(ctx, dbq.CountClassGroupsInParams{ClassID: *c.ClassID, OrgID: c.OrgID, Ids: []uuid.UUID{id}})
		if err != nil {
			return f, err
		}
		if n != 1 {
			return f, httpx.BadRequest("unknown_group", "group: a group of the class")
		}
		f.Group = &id
	}
	day := func(s, name string, next bool) (*time.Time, error) {
		if s == "" {
			return nil, nil
		}
		d, err := time.ParseInLocation(dayLayout, s, loc)
		if err != nil {
			return nil, httpx.BadRequest("invalid_filter", name+": YYYY-MM-DD")
		}
		if next {
			d = d.AddDate(0, 0, 1)
		}
		return &d, nil
	}
	var err error
	if f.from, err = day(f.From, "from", false); err != nil {
		return f, err
	}
	if f.to, err = day(f.To, "to", true); err != nil {
		return f, err
	}
	if f.from != nil && f.to != nil && !f.from.Before(*f.to) {
		return f, httpx.BadRequest("invalid_filter", "to: on or after from")
	}
	return f, nil
}

// counts reads the filtered set's counts and decides whether its anonymous
// responses show: at least MinAnonymousResults of them and, when a filter
// is set, none or at least MinAnonymousResults of the survey's anonymous
// responses left out by it (else the difference between the filtered and
// the whole results would show one or a few answers).
func (f *filter) counts(ctx context.Context, q *dbq.Queries, sv dbq.Survey) (ResultCounts, error) {
	x, err := q.SurveyResultCounts(ctx, dbq.SurveyResultCountsParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group})
	if err != nil {
		return ResultCounts{}, err
	}
	floor := minAnonymous(sv)
	f.anon = x.Anonymous >= floor
	if f.anon && (f.Source != "" || f.Group != nil || f.from != nil || f.to != nil) {
		all, err := q.CountAnonymousResponses(ctx, dbq.CountAnonymousResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID})
		if err != nil {
			return ResultCounts{}, err
		}
		if left := all - x.Anonymous; left > 0 && left < floor {
			f.anon = false
		}
	}
	out := ResultCounts{Responses: x.Total, Class: x.Class, Public: x.Public, Anonymous: x.Anonymous}
	if !f.anon {
		out.Withheld = x.Anonymous
		out.Responses -= x.Anonymous
	}
	return out, nil
}

func pct(n, of int64) float64 {
	if of <= 0 {
		return 0
	}
	return math.Round(float64(n)*1000/float64(of)) / 10
}

// results answers GET …/{sid}/results?source&group&from&to: {results}.
// Summaries per question in the form's order (statements left out): counts
// and percentages for choices, yes/no, grids and ratings; mean, median,
// min and max for numbers; the range of dates; a ranking's mean places;
// the latest texts. A fixed number of statements whatever the survey's size.
func (s *Service) results(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sv := x.Survey
	loc, o, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	f, err := parseFilters(ctx, r, q, c, loc)
	if err != nil {
		return err
	}
	counts, err := f.counts(ctx, q, sv)
	if err != nil {
		return err
	}
	// A global survey has no class to reach (and is public).
	if sv.Access != AccessPublic && !c.global() {
		reach, err := q.SurveyResultReach(ctx, dbq.SurveyResultReachParams{SurveyID: sv.ID, ClassID: *c.ClassID, OrgID: c.OrgID, GroupIds: sv.GroupIds})
		if err != nil {
			return err
		}
		counts.Targeted, counts.Respondents = reach.Targeted, reach.Answered
		if reach.Targeted > 0 {
			rate := math.Round(float64(reach.Answered)*1000/float64(reach.Targeted)) / 1000
			counts.Rate = &rate
		}
	}
	cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return err
	}
	out := Results{SurveyID: sv.ID, Anonymous: sv.Anonymous, Access: sv.Access, State: state(sv, s.now()), Timezone: o.Timezone,
		Filters: f.Filters, MinAnonymous: int(minAnonymous(sv)), Counts: counts, Questions: []QuestionResult{}}
	qs, err := summarise(ctx, q, sv, cf, f)
	if err != nil {
		return err
	}
	out.Questions = qs
	return httpx.JSON(w, http.StatusOK, map[string]Results{"results": out})
}

// summarise reads the filtered set's aggregates (six statements) and
// shapes them per question.
func summarise(ctx context.Context, q *dbq.Queries, sv dbq.Survey, cf *compiled, f filter) ([]QuestionResult, error) {
	out := make([]QuestionResult, 0, len(cf.questions))
	if len(cf.questions) == 0 {
		return out, nil
	}
	stats, err := q.SurveyResultStats(ctx, dbq.SurveyResultStatsParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon})
	if err != nil {
		return nil, err
	}
	answered, err := q.SurveyResultAnswered(ctx, dbq.SurveyResultAnsweredParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon})
	if err != nil {
		return nil, err
	}
	choices, err := q.SurveyResultChoices(ctx, dbq.SurveyResultChoicesParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon, Lim: choiceBound(cf)})
	if err != nil {
		return nil, err
	}
	var ratings []uuid.UUID
	for _, cq := range cf.questions {
		if cq.q.Type == Rating {
			ratings = append(ratings, cq.id)
		}
	}
	var numbers []dbq.SurveyResultNumberCountsRow
	if len(ratings) > 0 {
		numbers, err = q.SurveyResultNumberCounts(ctx, dbq.SurveyResultNumberCountsParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
			FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon, QuestionIds: ratings})
		if err != nil {
			return nil, err
		}
	}
	texts, err := q.SurveyResultTexts(ctx, dbq.SurveyResultTextsParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon})
	if err != nil {
		return nil, err
	}

	type key struct {
		q    uuid.UUID
		item string
	}
	statOf := map[key]dbq.SurveyResultStatsRow{}
	for _, x := range stats {
		statOf[key{x.QuestionID, x.Item}] = x
	}
	answeredOf := map[uuid.UUID]int64{}
	for _, x := range answered {
		answeredOf[x.QuestionID] = x.Answered
	}
	type choice struct{ n, posSum, firsts int64 }
	choiceOf := map[key]map[string]choice{}
	for _, x := range choices {
		k := key{x.QuestionID, x.Item}
		if choiceOf[k] == nil {
			choiceOf[k] = map[string]choice{}
		}
		choiceOf[k][x.Value] = choice{x.N, x.PosSum, x.Firsts}
	}
	numbersOf := map[uuid.UUID][]dbq.SurveyResultNumberCountsRow{}
	for _, x := range numbers {
		numbersOf[x.QuestionID] = append(numbersOf[x.QuestionID], x)
	}
	textsOf := map[uuid.UUID][]string{}
	for _, x := range texts {
		textsOf[x.QuestionID] = append(textsOf[x.QuestionID], x.Text)
	}
	// counted lists a question's options with their counts and percentages.
	counted := func(opts []Option, got map[string]choice, of int64) []OptionCount {
		res := make([]OptionCount, 0, len(opts))
		for _, o := range opts {
			n := got[o.Value].n
			res = append(res, OptionCount{Value: o.Value, Label: o.Label, Count: n, Percent: pct(n, of)})
		}
		return res
	}

	for _, cq := range cf.questions {
		qq := cq.q
		if qq.Type == Statement {
			continue
		}
		res := QuestionResult{Key: qq.Key, Type: qq.Type, Label: qq.Label, Answered: answeredOf[cq.id]}
		st := statOf[key{cq.id, ""}]
		switch qq.Type {
		case SingleChoice, MultipleChoice:
			res.Options = counted(qq.Options, choiceOf[key{cq.id, ""}], res.Answered)
			if qq.Settings.AllowOther {
				n := st.Others
				res.Other = &n
				res.Texts = textsOf[cq.id]
			}
		case YesNo:
			res.Options = []OptionCount{{Value: "yes", Label: "yes", Count: st.Yes, Percent: pct(st.Yes, res.Answered)},
				{Value: "no", Label: "no", Count: st.No, Percent: pct(st.No, res.Answered)}}
		case Likert:
			res.Rows = make([]RowResult, 0, len(qq.Rows))
			for _, row := range qq.Rows {
				n := statOf[key{cq.id, row.Value}].Answered
				res.Rows = append(res.Rows, RowResult{Value: row.Value, Label: row.Label, Answered: n,
					Options: counted(qq.Options, choiceOf[key{cq.id, row.Value}], n)})
			}
		case Ranking:
			got := choiceOf[key{cq.id, ""}]
			res.Ranking = make([]RankItem, 0, len(qq.Options))
			for _, o := range qq.Options {
				it := RankItem{Value: o.Value, Label: o.Label}
				if c := got[o.Value]; c.n > 0 {
					it.MeanPosition = math.Round(float64(c.posSum)*100/float64(c.n)) / 100
					it.First = c.firsts
				}
				res.Ranking = append(res.Ranking, it)
			}
		case Number, Slider, Rating:
			if st.Numbers > 0 {
				res.Numbers = &NumberStats{Count: st.Numbers, Mean: math.Round(st.Mean*1000) / 1000, Median: st.Median, Min: st.MinValue, Max: st.MaxValue}
			}
			if qq.Type == Rating {
				res.Options = []OptionCount{}
				for _, x := range numbersOf[cq.id] {
					res.Options = append(res.Options, OptionCount{Value: x.Value, Label: x.Value, Count: x.N, Percent: pct(x.N, res.Answered)})
				}
			}
		case Date, Time, DateTime:
			if res.Answered > 0 {
				res.Range = &Range{Min: st.MinValue, Max: st.MaxValue}
			}
		default: // the text types
			res.Texts = textsOf[cq.id]
		}
		if res.Texts == nil && qq.Type != SingleChoice && qq.Type != MultipleChoice && isText(qq.Type) {
			res.Texts = []string{}
		}
		out = append(out, res)
	}
	return out, nil
}

// choiceBound is the most rows SurveyResultChoices can return for the
// form: one per declared option of each question, per grid row for a
// grid (only declared values are stored), so its LIMIT never cuts.
func choiceBound(cf *compiled) int32 {
	n := 1
	for _, cq := range cf.questions {
		rows := 1
		if cq.q.Type == Likert {
			rows = max(len(cq.q.Rows), 1)
		}
		n += rows * len(cq.q.Options)
	}
	return int32(n)
}

func isText(t string) bool {
	return slices.Contains([]string{ShortText, LongText, Email, URL, Phone}, t)
}

// page reads limit and offset.
func page(r *http.Request) (limit, offset int32, err error) {
	limit, offset = pageDefault, 0
	v := r.URL.Query()
	if s := v.Get("limit"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || n > pageMax {
			return 0, 0, httpx.BadRequest("invalid_filter", "limit: 1 to 100")
		}
		limit = int32(n)
	}
	if s := v.Get("offset"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 0 || n > maxOffset {
			return 0, 0, httpx.BadRequest("invalid_filter", "offset: 0 to 7000")
		}
		offset = int32(n)
	}
	return limit, offset, nil
}

func responseView(id uuid.UUID, source string, member *uuid.UUID, name string, submitted, updated time.Time, answers map[string]json.RawMessage) ResponseView {
	v := ResponseView{ID: id, Source: source, SubmittedAt: submitted, UpdatedAt: updated, Answers: answers}
	if member != nil {
		v.Member = &ResponseMember{ID: *member, Name: name}
	}
	if v.Answers == nil {
		v.Answers = map[string]json.RawMessage{}
	}
	return v
}

// responses answers GET …/{sid}/responses?source&group&from&to&limit&offset:
// {responses, counts, limit, offset}, newest first, with their answers by
// key; the student's name for an identified response only. The anonymous
// responses of a set below the survey's floor (minAnonymous) are left out.
func (s *Service) responses(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sv := x.Survey
	loc, _, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	f, err := parseFilters(ctx, r, q, c, loc)
	if err != nil {
		return err
	}
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	counts, err := f.counts(ctx, q, sv)
	if err != nil {
		return err
	}
	rows, err := q.SurveyResponsesPage(ctx, dbq.SurveyResponsesPageParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon, Lim: limit, Off: offset})
	if err != nil {
		return err
	}
	out := make([]ResponseView, 0, len(rows))
	if len(rows) > 0 {
		cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(rows))
		for i, x := range rows {
			ids[i] = x.ID
		}
		as, err := q.SurveyAnswers(ctx, dbq.SurveyAnswersParams{ResponseIds: ids, SurveyID: sv.ID, OrgID: sv.OrgID})
		if err != nil {
			return err
		}
		by := answersOf(cf, as)
		for _, x := range rows {
			out = append(out, responseView(x.ID, x.Source, x.MemberID, x.DisplayName, x.SubmittedAt, x.UpdatedAt, by[x.ID]))
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"responses": out, "counts": counts, "min_anonymous": minAnonymous(sv),
		"limit": limit, "offset": offset})
}

// response answers GET …/{sid}/responses/{rid}: {response}. 404 for a
// response not the survey's, and for an anonymous one while the survey has
// fewer anonymous responses than its floor (minAnonymous).
func (s *Service) response(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	sv := x.Survey
	one, err := q.SurveyResponseOne(ctx, dbq.SurveyResponseOneParams{ID: rid, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return noRows(err)
	}
	if one.MemberID == nil {
		n, err := q.CountAnonymousResponses(ctx, dbq.CountAnonymousResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID})
		if err != nil {
			return err
		}
		if n < minAnonymous(sv) {
			return httpx.NotFound("not_found")
		}
	}
	cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return err
	}
	as, err := q.SurveyAnswers(ctx, dbq.SurveyAnswersParams{ResponseIds: []uuid.UUID{rid}, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return err
	}
	v := responseView(one.ID, one.Source, one.MemberID, one.DisplayName, one.SubmittedAt, one.UpdatedAt, answersOf(cf, as)[rid])
	return httpx.JSON(w, http.StatusOK, map[string]ResponseView{"response": v})
}

// respondents answers GET …/{sid}/respondents: {respondents, targeted,
// answered}: the targeted active students and anyone who answered, with
// how often (an anonymous survey too: who answered, never what).
func (s *Service) respondents(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sv := x.Survey
	if c.global() {
		return httpx.NotFound("not_found") // no respondents without a class
	}
	rows, err := q.SurveyRespondentList(ctx, dbq.SurveyRespondentListParams{SurveyID: sv.ID, ClassID: *c.ClassID, OrgID: c.OrgID, GroupIds: sv.GroupIds})
	if err != nil {
		return err
	}
	out := make([]Respondent, 0, len(rows))
	var answered int64
	for _, x := range rows {
		if x.SubmittedCount > 0 {
			answered++
		}
		out = append(out, Respondent{MemberID: x.MemberID, Name: x.DisplayName, Status: x.Status, SubmittedCount: x.SubmittedCount})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"respondents": out, "answered": answered})
}
