package surveys

// The built-in templates (course evaluation, mid-term feedback, exit
// ticket), in French and Arabic. A create from a template copies its form;
// the professor edits it like any other.

import "encoding/json"

// template is a built-in survey.
type template struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Questions   int    `json:"questions"`
	Form        Form   `json:"-"`
}

var templateKeys = []string{"course_evaluation", "midterm_feedback", "exit_ticket"}

// words holds a template's texts in one language.
type words struct {
	title, description string
	labels             []string // the questions' labels, in order
	options            [][]string
}

var templateWords = map[string]map[string]words{
	"fr": {
		"course_evaluation": {title: "Évaluation du cours", description: "Votre avis nous aide à améliorer ce cours.",
			labels: []string{"Note globale du cours", "Votre avis sur…", "La charge de travail était…", "Ce qui vous a le plus aidé", "Ce qui pourrait être amélioré"},
			options: [][]string{{"La clarté des explications", "L’organisation du cours", "Les supports", "Les travaux pratiques"},
				{"Pas du tout d’accord", "Pas d’accord", "Neutre", "D’accord", "Tout à fait d’accord"},
				{"Trop légère", "Adaptée", "Trop lourde"}}},
		"midterm_feedback": {title: "Retour de mi-semestre", description: "Quelques questions rapides pour ajuster la suite du semestre.",
			labels:  []string{"Le rythme du cours vous convient-il ?", "Le rythme est…", "Qu’aimeriez-vous changer ?"},
			options: [][]string{{"Trop lent", "Adapté", "Trop rapide"}}},
		"exit_ticket": {title: "Ticket de sortie", description: "Deux minutes à la fin de la séance.",
			labels: []string{"Qu’avez-vous appris aujourd’hui ?", "Votre compréhension de la séance", "Une question qui vous reste ?"}},
	},
	"ar": {
		"course_evaluation": {title: "تقييم المقرر", description: "يساعدنا رأيك على تحسين هذا المقرر.",
			labels: []string{"التقييم العام للمقرر", "رأيك في…", "عبء العمل كان…", "أكثر ما ساعدك", "ما يمكن تحسينه"},
			options: [][]string{{"وضوح الشرح", "تنظيم المقرر", "الوسائط", "الأعمال التطبيقية"},
				{"غير موافق إطلاقًا", "غير موافق", "محايد", "موافق", "موافق تمامًا"},
				{"خفيف جدًا", "مناسب", "ثقيل جدًا"}}},
		"midterm_feedback": {title: "ملاحظات منتصف الفصل", description: "أسئلة سريعة لتعديل ما تبقى من الفصل.",
			labels:  []string{"هل يناسبك إيقاع المقرر؟", "الإيقاع…", "ما الذي تود تغييره؟"},
			options: [][]string{{"بطيء جدًا", "مناسب", "سريع جدًا"}}},
		"exit_ticket": {title: "بطاقة الخروج", description: "دقيقتان في نهاية الحصة.",
			labels: []string{"ماذا تعلمت اليوم؟", "مدى فهمك للحصة", "سؤال ما زال لديك؟"}},
	},
}

func opts(labels []string, values ...string) []Option {
	out := make([]Option, len(labels))
	for i, l := range labels {
		out[i] = Option{Value: values[i], Label: l}
	}
	return out
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// build makes a template's form in one language.
func build(key string, w words) Form {
	q := func(k, typ string, label string, required bool) Question {
		return Question{Key: k, Type: typ, Label: label, Required: required, Options: []Option{}, Rows: []Option{}}
	}
	var qs []Question
	switch key {
	case "course_evaluation":
		overall := q("overall", Rating, w.labels[0], true)
		overall.Settings = Settings{Min: raw("1"), Max: raw("5")}
		grid := q("aspects", Likert, w.labels[1], false)
		grid.Rows = opts(w.options[0], "clarity", "organisation", "materials", "practicals")
		grid.Options = opts(w.options[1], "1", "2", "3", "4", "5")
		load := q("workload", SingleChoice, w.labels[2], false)
		load.Options = opts(w.options[2], "light", "fair", "heavy")
		helped := q("helped", LongText, w.labels[3], false)
		improve := q("improve", LongText, w.labels[4], false)
		qs = []Question{overall, grid, load, helped, improve}
	case "midterm_feedback":
		ok := q("pace_ok", YesNo, w.labels[0], true)
		pace := q("pace", SingleChoice, w.labels[1], true)
		pace.Options = opts(w.options[0], "slow", "fair", "fast")
		pace.Logic = &Rule{Action: "show", When: Condition{Question: "pace_ok", Op: "equals", Value: raw("false")}}
		change := q("change", LongText, w.labels[2], false)
		qs = []Question{ok, pace, change}
	case "exit_ticket":
		learned := q("learned", ShortText, w.labels[0], true)
		understood := q("understood", Rating, w.labels[1], true)
		understood.Settings = Settings{Min: raw("1"), Max: raw("5"), Display: "numbers"}
		left := q("question", LongText, w.labels[2], false)
		qs = []Question{learned, understood, left}
	}
	return Form{Pages: []Page{{Questions: qs}}}
}

func lang(locale string) string {
	if locale == "ar" {
		return "ar"
	}
	return "fr"
}

// templateForm is a template in a language (fr by default).
func templateForm(key, locale string) (template, bool) {
	w, ok := templateWords[lang(locale)][key]
	if !ok {
		return template{}, false
	}
	f := build(key, w)
	return template{Key: key, Title: w.title, Description: w.description, Questions: len(f.Pages[0].Questions), Form: f}, true
}

// templateList lists the templates in a language.
func templateList(locale string) []template {
	out := make([]template, 0, len(templateKeys))
	for _, k := range templateKeys {
		t, _ := templateForm(k, locale)
		out = append(out, t)
	}
	return out
}
