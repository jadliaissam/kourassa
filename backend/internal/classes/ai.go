package classes

// A class's AI settings (M9-T07, M9 decision 10; docs/specs/ai.md "Class AI
// settings"): the language of the AI's grading comments for the class, set by
// the owner professor. (The students' AI notice was removed, AI-T01s.)

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// AILanguages are a class's AI comment languages.
var AILanguages = []string{"fr", "ar", "en"}

func validAILanguage(l string) bool {
	for _, x := range AILanguages {
		if l == x {
			return true
		}
	}
	return false
}

// setAI answers PUT /app/classes/{id}/ai-settings {ai_language}: {class}.
// ai_language is required (400 invalid_settings); a language outside fr, ar,
// en is 400 invalid_ai_language. Any other key is 400 bad_request (the strict
// decoder), ai_notice_enabled included since AI-T01s: a tab opened before
// shows its save error on that switch, and its language saves still work.
// The owner's class only (another's 404), refused on a read-only class (409
// class_read_only) and under impersonation (403, authz). A save that changes
// nothing writes nothing; a change is audited class.ai_settings_changed with
// the new language code.
func (s *Service) setAI(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	var in struct {
		Language *string `json:"ai_language"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Language == nil {
		return httpx.BadRequest("invalid_settings", "ai_language is required")
	}
	if !validAILanguage(*in.Language) {
		return httpx.BadRequest("invalid_ai_language", "ai_language is fr, ar or en")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	if lang := *in.Language; lang != c.AiLanguage {
		if c, err = q.SetClassAI(ctx, dbq.SetClassAIParams{AiLanguage: lang, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.ai_settings_changed", "class", id, map[string]any{"ai_language": lang}); err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}
