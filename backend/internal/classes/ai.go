package classes

// A class's AI settings (M9-T07, M9 decision 10; docs/specs/ai.md "Class AI
// settings"): the language of the AI's grading comments for the class, and
// the notice its students see on the class page ("Votre enseignant peut
// utiliser un assistant IA…"), on by default (owner, 2026-11-18). The owner
// professor sets both.

import (
	"encoding/json"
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

// setAI answers PUT /app/classes/{id}/ai-settings {ai_language?,
// ai_notice_enabled?}: {class}. Each is optional (an absent one is kept) but
// one is required (400 invalid_settings); a language outside fr, ar, en is
// 400 invalid_ai_language. The owner's class only (another's 404), refused on
// a read-only class (409 class_read_only) and under impersonation (403,
// authz). A save that changes nothing writes nothing; a change is audited
// class.ai_settings_changed with the changed values only (a language code,
// a boolean).
func (s *Service) setAI(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	var in struct {
		Language *string         `json:"ai_language"`
		Notice   json.RawMessage `json:"ai_notice_enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var notice *bool
	if len(in.Notice) > 0 {
		// null is refused, never read as false (it would hide the notice).
		if string(in.Notice) == "null" {
			return httpx.BadRequest("invalid_settings", "ai_notice_enabled is true or false")
		}
		var b bool
		if err := json.Unmarshal(in.Notice, &b); err != nil {
			return httpx.BadRequest("invalid_settings", "ai_notice_enabled is true or false")
		}
		notice = &b
	}
	if in.Language == nil && notice == nil {
		return httpx.BadRequest("invalid_settings", "ai_language or ai_notice_enabled is required")
	}
	if in.Language != nil && !validAILanguage(*in.Language) {
		return httpx.BadRequest("invalid_ai_language", "ai_language is fr, ar or en")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	lang, on := c.AiLanguage, c.AiNoticeEnabled
	changes := map[string]any{}
	if in.Language != nil && *in.Language != lang {
		lang = *in.Language
		changes["ai_language"] = lang
	}
	if notice != nil && *notice != on {
		on = *notice
		changes["ai_notice_enabled"] = on
	}
	if len(changes) > 0 {
		if c, err = q.SetClassAI(ctx, dbq.SetClassAIParams{AiLanguage: lang, AiNoticeEnabled: on, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.ai_settings_changed", "class", id, changes); err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": view(c, course, semester)})
}
