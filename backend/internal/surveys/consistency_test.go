package surveys_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/surveys"
)

// TestSurveyChildClassConsistency (SG-T01s): a child row takes its
// class_id from its survey row. After every write path of a class survey
// (create from a template, form replace and wording, access, open, a
// student's submit and edit, a public submit, a recipe, a duplicate), no
// child row has a NULL class_id and none names another class than its
// survey's.
func TestSurveyChildClassConsistency(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = true WHERE id = $1`, w.A.Org.ID)
	class, _ := f.class(t, "L3")
	path := fmt.Sprintf("/app/classes/%s/surveys", class)

	tpl := survey(t, f.do("POST", path, `{"template":"course_evaluation","locale":"fr"}`, w.ProfA), http.StatusCreated)
	base := f.newSurvey(t, class, `{"allow_edit":true}`)
	survey(t, f.do("PUT", base+"/access", `{"access":"both","public_cap":10}`, w.ProfA), http.StatusOK)
	sv := f.open(t, base)
	rec := f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"Amina","age":20,"fav":"a","grid":{"r1":"1"}}}`, w.StudentAC)
	my := mine(t, rec, http.StatusCreated)
	if len(my.Responses) != 1 {
		t.Fatalf("student responses: %+v", my.Responses)
	}
	mine(t, f.do("PUT", meOf(base)+"/responses/"+my.Responses[0].ID.String(), `{"answers":{"name":"Amina","fav":"b","why":"oui"}}`, w.StudentAC),
		http.StatusOK)
	ps, dev := f.publicForm(t, sv.PublicLink.Token, nil)
	f.later()
	if rec := f.publicSubmit(sv.PublicLink.Token, ps, `{"name":"Anon"}`, dev, ""); rec.Code != http.StatusCreated {
		t.Fatalf("public submit: %d %s", rec.Code, rec.Body)
	}
	// The wording of an answered form.
	cur := survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK).Form
	cur.Pages[0].Questions[0].Label = "Nom complet"
	b, err := json.Marshal(cur)
	if err != nil {
		t.Fatal(err)
	}
	survey(t, f.do("PUT", base+"/form", string(b), w.ProfA), http.StatusOK)
	if rec := f.do("POST", base+"/export/recipes", `{"name":"R","config":{"format":{}}}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("recipe: %d %s", rec.Code, rec.Body)
	}
	dup := survey(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusCreated)

	for _, table := range []string{"survey_pages", "survey_questions", "survey_options", "survey_logic", "survey_responses",
		"survey_answers", "survey_respondents", "survey_drafts", "survey_public_devices", "survey_recipes"} {
		if n := f.count(t, `SELECT count(*) FROM `+table+` x JOIN surveys s ON s.id = x.survey_id
			WHERE s.scope = 'class' AND x.class_id IS DISTINCT FROM s.class_id`); n != 0 {
			t.Errorf("%s: %d rows whose class_id is not their class survey's", table, n)
		}
	}
	// Every write path above left rows to check.
	for table, survey := range map[string]any{"survey_pages": tpl.ID, "survey_logic": dup.ID, "survey_answers": sv.ID,
		"survey_public_devices": sv.ID, "survey_recipes": sv.ID, "survey_options": dup.ID} {
		if n := f.count(t, `SELECT count(*) FROM `+table+` WHERE survey_id = $1 AND class_id = $2`, survey, class); n == 0 {
			t.Errorf("%s: no row for survey %v", table, survey)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM surveys WHERE scope <> 'class' OR owner_id IS NOT NULL OR class_id IS NULL`); n != 0 {
		t.Errorf("%d class surveys with a global shape", n)
	}
}
