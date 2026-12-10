package surveys

// Export recipes (SV-T05s): a whole export configuration saved by name on
// a survey, listed, loaded, changed and deleted; a recipe of any survey the
// professor owns can be copied onto another one whose columns (question
// keys) match. Spec: docs/specs/surveys.md §9.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Recipe is a saved export configuration.
type Recipe struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Config    json.RawMessage `json:"config"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// MyRecipe is one of the caller's recipes, on any survey they own.
type MyRecipe struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	SurveyID    uuid.UUID `json:"survey_id"`
	SurveyTitle string    `json:"survey_title"`
	// ClassID and ClassTitle are null for a global survey's recipe.
	ClassID    *uuid.UUID `json:"class_id"`
	ClassTitle *string    `json:"class_title"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type recipeBody struct {
	Name   string        `json:"name"`
	Config *ExportConfig `json:"config"`
	From   *uuid.UUID    `json:"from"`
}

// listRecipes answers GET …/{sid}/export/recipes: {recipes}, by name.
func (s *Service) listRecipes(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	_, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return err
	}
	rows, err := q.ListSurveyRecipes(r.Context(), dbq.ListSurveyRecipesParams{SurveyID: x.Survey.ID, OrgID: x.Survey.OrgID})
	if err != nil {
		return err
	}
	out := make([]Recipe, 0, len(rows))
	for _, x := range rows {
		out = append(out, Recipe{x.ID, x.Name, x.Recipe, x.CreatedAt, x.UpdatedAt})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"recipes": out})
}

// myRecipes answers GET /app/surveys/export-recipes: the caller's recipes
// across the surveys they own in the active org (their classes' and their
// global surveys', class_id and class_title null), newest first (to copy
// one onto another survey, in either scope).
func (s *Service) myRecipes(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	rows, err := q.MySurveyRecipes(r.Context(), dbq.MySurveyRecipesParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	out := make([]MyRecipe, 0, len(rows))
	for _, x := range rows {
		out = append(out, MyRecipe{x.ID, x.Name, x.SurveyID, x.SurveyTitle, x.ClassID, x.ClassTitle, x.UpdatedAt})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"recipes": out})
}

// recipeConfig checks a recipe's name and configuration against the
// survey's columns and returns the configuration to store.
func recipeConfig(r *http.Request, q *dbq.Queries, sv dbq.Survey, name string, cfg *ExportConfig) (string, []byte, error) {
	name = strings.TrimSpace(name)
	if name == "" || runes(name) > maxRecipeName || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", nil, httpx.BadRequest("invalid_recipe", "name: 1 to 100 characters")
	}
	cf, err := loadForm(r.Context(), q, sv.OrgID, sv.ID)
	if err != nil {
		return "", nil, err
	}
	if err := normalizeConfig(cfg); err != nil {
		return "", nil, err
	}
	if _, err := compilePlan(cfg, catalogOf(cf, sv.Anonymous, cfg)); err != nil {
		return "", nil, err
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", nil, err
	}
	if len(b) > maxRecipeBytes {
		return "", nil, httpx.BadRequest("invalid_recipe", "the recipe is over 64 KB")
	}
	return name, b, nil
}

// checkRecipeSlot refuses a name taken on the survey (409
// recipe_name_taken) or a recipe past MaxRecipes (409 too_many_recipes);
// the survey row is locked.
func checkRecipeSlot(r *http.Request, q *dbq.Queries, sv dbq.Survey, name string, except uuid.UUID, adding bool) error {
	n, err := q.CountSurveyRecipes(r.Context(), dbq.CountSurveyRecipesParams{Name: name, ExceptID: except, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return err
	}
	if n.Taken > 0 {
		return httpx.Conflict("recipe_name_taken", "a recipe of this survey has this name")
	}
	if adding && n.N >= MaxRecipes {
		return httpx.Conflict("too_many_recipes", "at most 50 recipes per survey")
	}
	return nil
}

// createRecipe answers POST …/{sid}/export/recipes: body {name, config}
// or {name, from} (a recipe of any survey the caller owns, copied when
// its columns exist here). 201 {recipe}.
func (s *Service) createRecipe(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	var body recipeBody
	if err := httpx.DecodeJSONLimit(w, r, &body, exportBodyLimit); err != nil {
		return err
	}
	ctx := r.Context()
	cfg := body.Config
	switch {
	case (body.Config == nil) == (body.From == nil):
		return httpx.BadRequest("invalid_recipe", "config or from")
	case body.From != nil:
		src, err := q.OwnedSurveyRecipe(ctx, dbq.OwnedSurveyRecipeParams{ID: *body.From, OrgID: c.OrgID, OwnerID: a.AccountID})
		if err != nil {
			return noRows(err)
		}
		if cfg, err = decodeConfig(src.Recipe); err != nil {
			return err
		}
	}
	name, b, err := recipeConfig(r, q, sv, body.Name, cfg)
	if err != nil {
		return err
	}
	if err := checkRecipeSlot(r, q, sv, name, uuid.Nil, true); err != nil {
		return err
	}
	x, err := q.CreateSurveyRecipe(ctx, dbq.CreateSurveyRecipeParams{ID: db.NewID(), SurveyID: sv.ID, OrgID: sv.OrgID,
		Name: name, Recipe: b})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.recipe_created", "survey_recipe", x.ID,
		c.meta(map[string]any{"survey": sv.ID, "from": body.From})); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Recipe{"recipe": {x.ID, x.Name, x.Recipe, x.CreatedAt, x.UpdatedAt}})
}

// updateRecipe answers PUT …/{sid}/export/recipes/{rid}: body {name,
// config}, both replaced. {recipe}.
func (s *Service) updateRecipe(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetSurveyRecipe(ctx, dbq.GetSurveyRecipeParams{ID: rid, SurveyID: sv.ID, OrgID: sv.OrgID}); err != nil {
		return noRows(err)
	}
	var body recipeBody
	if err := httpx.DecodeJSONLimit(w, r, &body, exportBodyLimit); err != nil {
		return err
	}
	if body.Config == nil || body.From != nil {
		return httpx.BadRequest("invalid_recipe", "name and config")
	}
	name, b, err := recipeConfig(r, q, sv, body.Name, body.Config)
	if err != nil {
		return err
	}
	if err := checkRecipeSlot(r, q, sv, name, rid, false); err != nil {
		return err
	}
	x, err := q.UpdateSurveyRecipe(ctx, dbq.UpdateSurveyRecipeParams{Name: name, Recipe: b, ID: rid, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return noRows(err)
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.recipe_updated", "survey_recipe", x.ID, c.meta(map[string]any{"survey": sv.ID})); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Recipe{"recipe": {x.ID, x.Name, x.Recipe, x.CreatedAt, x.UpdatedAt}})
}

// deleteRecipe answers DELETE …/{sid}/export/recipes/{rid}: 204.
func (s *Service) deleteRecipe(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.DeleteSurveyRecipe(ctx, dbq.DeleteSurveyRecipeParams{ID: rid, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.recipe_deleted", "survey_recipe", rid, c.meta(map[string]any{"survey": sv.ID})); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
