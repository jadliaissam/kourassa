package rubrics

// Built-in templates (UX12-T05s, decision 13 of docs/plans/UX.md): three
// rubrics per language, constants of the code, never stored until a
// professor copies one into their library ("à partir d'un modèle").

import (
	"net/http"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The template keys, the same in each language.
const (
	TemplateReport       = "report"
	TemplatePresentation = "presentation"
	TemplateProject      = "project"
)

// Languages are the languages templates exist in.
var Languages = []string{"fr", "ar"}

// TemplateCriterion is a template's criterion: no ids (a copy gets new ones).
type TemplateCriterion struct {
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Levels      []TemplateLevel `json:"levels"`
}

// TemplateLevel is a template's level.
type TemplateLevel struct {
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Points      float64 `json:"points"`
}

// Template is one built-in rubric.
type Template struct {
	Key         string              `json:"key"`
	Language    string              `json:"language"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Criteria    []TemplateCriterion `json:"criteria"`
	TotalPoints float64             `json:"total_points"`
}

// crit builds a criterion whose four levels are named by names and worth pts.
func crit(title, description string, names [4]string, pts [4]float64) TemplateCriterion {
	c := TemplateCriterion{Title: title, Description: description}
	for i := range names {
		c.Levels = append(c.Levels, TemplateLevel{Title: names[i], Points: pts[i]})
	}
	return c
}

var (
	levelsFr = [4]string{"Insuffisant", "Passable", "Bien", "Très bien"}
	levelsAr = [4]string{"غير كافٍ", "مقبول", "جيد", "جيد جدًا"}
	pts6     = [4]float64{0, 2, 4, 6}
	pts4     = [4]float64{0, 1, 3, 4}
	pts3     = [4]float64{0, 1, 2, 3}
	pts8     = [4]float64{0, 3, 6, 8}
	pts5     = [4]float64{0, 2, 4, 5}
)

// templates are the built-in rubrics, each worth 20 points, in display
// order per language.
var templates = []Template{
	{Key: TemplateReport, Language: "fr", Title: "Rapport écrit", Description: "Grille pour un rapport, un mémoire ou un compte rendu.", Criteria: []TemplateCriterion{
		crit("Contenu et compréhension", "Le sujet est traité avec exactitude et complètement.", levelsFr, pts6),
		crit("Organisation", "Le plan est logique, les parties s'enchaînent.", levelsFr, pts4),
		crit("Analyse et esprit critique", "Les résultats sont discutés et les choix justifiés.", levelsFr, pts6),
		crit("Expression et références", "La langue est correcte, les sources citées.", levelsFr, pts4),
	}},
	{Key: TemplatePresentation, Language: "fr", Title: "Présentation orale", Description: "Grille pour un exposé ou une soutenance.", Criteria: []TemplateCriterion{
		crit("Maîtrise du sujet", "Le contenu est exact et approfondi.", levelsFr, pts6),
		crit("Structure et clarté", "L'exposé suit un fil clair et tient le temps.", levelsFr, pts4),
		crit("Supports visuels", "Les supports sont lisibles et utiles.", levelsFr, pts4),
		crit("Expression orale", "La voix, le rythme et le contact avec l'auditoire.", levelsFr, pts3),
		crit("Réponses aux questions", "Les réponses sont justes et argumentées.", levelsFr, pts3),
	}},
	{Key: TemplateProject, Language: "fr", Title: "Projet de programmation", Description: "Grille pour un projet ou un TP de programmation.", Criteria: []TemplateCriterion{
		crit("Fonctionnalités", "Le programme fait ce que demande le sujet.", levelsFr, pts8),
		crit("Qualité du code", "Le code est lisible, structuré et sans duplication.", levelsFr, pts5),
		crit("Tests", "Les cas importants sont testés.", levelsFr, pts4),
		crit("Documentation", "L'installation et l'usage sont expliqués.", levelsFr, pts3),
	}},
	{Key: TemplateReport, Language: "ar", Title: "تقرير مكتوب", Description: "سلم لتقييم تقرير أو مذكرة أو محضر.", Criteria: []TemplateCriterion{
		crit("المضمون والفهم", "الموضوع معالج بدقة وبشكل كامل.", levelsAr, pts6),
		crit("التنظيم", "الخطة منطقية والأجزاء مترابطة.", levelsAr, pts4),
		crit("التحليل والتفكير النقدي", "النتائج مناقشة والاختيارات مبررة.", levelsAr, pts6),
		crit("الأسلوب والمراجع", "اللغة سليمة والمصادر موثقة.", levelsAr, pts4),
	}},
	{Key: TemplatePresentation, Language: "ar", Title: "عرض شفهي", Description: "سلم لتقييم عرض أو مناقشة.", Criteria: []TemplateCriterion{
		crit("التمكن من الموضوع", "المحتوى دقيق ومعمق.", levelsAr, pts6),
		crit("الهيكلة والوضوح", "العرض واضح التسلسل ويحترم الوقت.", levelsAr, pts4),
		crit("الوسائل البصرية", "الوسائل مقروءة ومفيدة.", levelsAr, pts4),
		crit("التعبير الشفهي", "الصوت والإيقاع والتواصل مع الحضور.", levelsAr, pts3),
		crit("الإجابة عن الأسئلة", "الإجابات صحيحة ومعللة.", levelsAr, pts3),
	}},
	{Key: TemplateProject, Language: "ar", Title: "مشروع برمجي", Description: "سلم لتقييم مشروع أو أشغال تطبيقية في البرمجة.", Criteria: []TemplateCriterion{
		crit("الوظائف", "البرنامج ينجز ما يطلبه الموضوع.", levelsAr, pts8),
		crit("جودة الشيفرة", "الشيفرة مقروءة ومنظمة ودون تكرار.", levelsAr, pts5),
		crit("الاختبارات", "الحالات المهمة مختبرة.", levelsAr, pts4),
		crit("التوثيق", "التثبيت والاستعمال مشروحان.", levelsAr, pts3),
	}},
}

func init() {
	for i := range templates {
		templates[i].TotalPoints = Total(templates[i].criteria())
	}
}

// criteria are the template's criteria without ids.
func (t Template) criteria() []Criterion {
	out := make([]Criterion, 0, len(t.Criteria))
	for _, c := range t.Criteria {
		x := Criterion{Title: c.Title, Description: c.Description}
		for _, l := range c.Levels {
			x.Levels = append(x.Levels, Level{Title: l.Title, Description: l.Description, Points: l.Points})
		}
		out = append(out, x)
	}
	return out
}

// Templates returns the built-in rubrics of language ("": every language).
func Templates(language string) []Template {
	out := []Template{}
	for _, t := range templates {
		if language == "" || t.Language == language {
			out = append(out, t)
		}
	}
	return out
}

func validLanguage(l string) bool {
	for _, x := range Languages {
		if x == l {
			return true
		}
	}
	return false
}

// templates answers GET /app/rubrics/templates?language=: {templates} (both
// languages without it; 400 invalid_language for another).
func (s *Service) templates(w http.ResponseWriter, r *http.Request, _ auth.Actor, _ *dbq.Queries) error {
	l := r.URL.Query().Get("language")
	if l != "" && !validLanguage(l) {
		return httpx.BadRequest("invalid_language", "language is fr or ar")
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"templates": Templates(l)})
}

// fromTemplate answers POST /app/rubrics/from-template {key, language}: 201
// {rubric}, a copy of the template in the library (new ids, rev 1) under
// the cap. 400 invalid_template for an unknown key or language.
func (s *Service) fromTemplate(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Key      string `json:"key"`
		Language string `json:"language"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, 4<<10); err != nil {
		return err
	}
	for _, t := range templates {
		if t.Key == in.Key && t.Language == in.Language {
			x, err := insert(r, a, q, t.Title, t.Description, withNewIDs(t.criteria()), map[string]any{"template": t.Key, "language": t.Language})
			if err != nil {
				return err
			}
			return respond(w, http.StatusCreated, x)
		}
	}
	return httpx.BadRequest("invalid_template", "no such template")
}
