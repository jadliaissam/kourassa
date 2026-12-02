package mailer

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

var arabicLetters = regexp.MustCompile(`\p{Arabic}`)

// Every template directory must have its subject, text and HTML in every
// locale, so a new email cannot ship in French only.
func TestEveryTemplateExistsInEveryLocale(t *testing.T) {
	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	if len(dirs) == 0 {
		t.Fatal("no templates")
	}
	for _, name := range dirs {
		files, err := fs.ReadDir(templateFS, "templates/"+name)
		if err != nil {
			t.Fatal(err)
		}
		have := map[string]bool{}
		for _, f := range files {
			have[f.Name()] = true
		}
		for _, loc := range Locales {
			for _, kind := range []string{"subject", "txt", "html"} {
				if f := loc + "." + kind + ".tmpl"; !have[f] {
					t.Errorf("template %q is missing %s", name, f)
				}
			}
		}
		if want := len(Locales) * 3; len(files) != want {
			t.Errorf("template %q has %d files, want %d (unexpected locale or kind?)", name, len(files), want)
		}
		// And each renders, in each locale, with no leftover placeholder.
		for _, loc := range Locales {
			keys, ok := RequiredData[name]
			if !ok {
				t.Fatalf("template %q has no RequiredData entry", name)
			}
			// Exactly the declared keys (plus "name", which the test template prints if present).
			data := map[string]string{"name": "Test"}
			for _, k := range keys {
				data[k] = "sample-" + k
			}
			r, err := Render(name, loc, data)
			if err != nil {
				t.Errorf("%s/%s: %v", name, loc, err)
				continue
			}
			for part, s := range map[string]string{"subject": r.Subject, "text": r.Text, "html": r.HTML} {
				if strings.TrimSpace(s) == "" || strings.Contains(s, "<no value>") {
					t.Errorf("%s/%s %s: empty or has <no value>: %q", name, loc, part, s)
				}
			}
		}
	}
	if !HasTemplate("test") || !strings.Contains(strings.Join(Names(), ","), "test") {
		t.Errorf("the test template is missing: %v", Names())
	}
}

func TestRenderFrench(t *testing.T) {
	r, err := Render("test", "fr", map[string]string{"name": "Aïcha"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.HTML, `lang="fr"`) || !strings.Contains(r.HTML, `dir="ltr"`) || strings.Contains(r.HTML, `dir="rtl"`) {
		t.Errorf("fr html direction:\n%s", r.HTML)
	}
	if !strings.Contains(r.HTML, "Bonjour Aïcha,") || !strings.Contains(r.Text, "Bonjour Aïcha,") {
		t.Errorf("greeting missing:\n%s\n%s", r.HTML, r.Text)
	}
	if arabicLetters.MatchString(r.Subject + r.Text + r.HTML) {
		t.Error("Arabic text in the French email")
	}
	if !strings.Contains(r.Text, "Kourassa") || strings.Contains(r.Text, "<") {
		t.Errorf("text part:\n%s", r.Text)
	}
	if !strings.Contains(r.HTML, "<title>Kourassa : e-mail de test</title>") {
		t.Errorf("title:\n%s", r.HTML)
	}
}

func TestRenderArabicIsRTL(t *testing.T) {
	r, err := Render("test", "ar", map[string]string{"name": "أحمد"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.HTML, `lang="ar"`) || !strings.Contains(r.HTML, `<html lang="ar" dir="rtl">`) || strings.Contains(r.HTML, `dir="ltr"`) {
		t.Errorf("ar html direction:\n%s", r.HTML)
	}
	if !strings.Contains(r.HTML, "text-align:right") || strings.Contains(r.HTML, "text-align:left") {
		t.Errorf("ar html alignment:\n%s", r.HTML)
	}
	for part, s := range map[string]string{"subject": r.Subject, "text": r.Text, "html": r.HTML} {
		if !arabicLetters.MatchString(s) {
			t.Errorf("no Arabic in the %s part: %q", part, s)
		}
	}
	if !strings.Contains(r.Text, "أحمد") {
		t.Errorf("name missing:\n%s", r.Text)
	}
}

func TestRenderEscapesDataInHTMLOnly(t *testing.T) {
	name := `<script>alert("x")</script> & co`
	r, err := Render("test", "fr", map[string]string{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.HTML, "<script>") || !strings.Contains(r.HTML, "&lt;script&gt;") {
		t.Errorf("HTML part is not escaped:\n%s", r.HTML)
	}
	if !strings.Contains(r.Text, name) {
		t.Errorf("text part should carry the value as is:\n%s", r.Text)
	}
}

func TestRenderLocaleFallbackAndUnknownTemplate(t *testing.T) {
	fr, _ := Render("test", "fr", nil)
	for _, loc := range []string{"", "en", "de-DE", "xx", "FR", " fr_FR "} {
		r, err := Render("test", loc, nil)
		if err != nil || r != fr {
			t.Errorf("locale %q did not fall back to French (err %v)", loc, err)
		}
	}
	ar, _ := Render("test", "ar", nil)
	for _, loc := range []string{"ar", "AR", "ar-MA", "ar_MA"} {
		if r, err := Render("test", loc, nil); err != nil || r != ar {
			t.Errorf("locale %q did not select Arabic (err %v)", loc, err)
		}
	}
	for _, name := range []string{"nope", "", "../layout", "test/../test", "layout"} {
		if _, err := Render(name, "fr", nil); err == nil {
			t.Errorf("template %q rendered", name)
		}
		if HasTemplate(name) {
			t.Errorf("HasTemplate(%q)", name)
		}
	}
}

func TestNormalizeLocale(t *testing.T) {
	for in, want := range map[string]string{"ar": "ar", "ar-MA": "ar", "fr": "fr", "fr-FR": "fr", "en": "fr", "": "fr", "AR": "ar"} {
		if got := NormalizeLocale(in); got != want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"a\nb":           "a b",
		"  a \r\n\t b  ": "a b",
		"a b":            "a b",
		"plain":          "plain",
		"":               "",
	} {
		if got := oneLine(in); got != want {
			t.Errorf("oneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

// A person's name keeps its order in the other script (docs/plans/NAMES.md,
// Rules): <bdi> in the HTML body, U+2068/U+2069 in the text part, the
// subject and the HTML title.
func TestRenderIsolatesNames(t *testing.T) {
	r, err := Render("grades_published", "ar", map[string]string{"class": "L3", "professor": "Ahmed Alami", "url": "https://x.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "\u2068Ahmed Alami\u2069") || !strings.Contains(r.HTML, "<bdi>Ahmed Alami</bdi>") {
		t.Errorf("grades_published:\n%s\n%s", r.Text, r.HTML)
	}
	f, err := Render("feedback", "fr", map[string]string{"org": "O", "author": "أحمد", "author_email": "a@x.test", "page": "/", "app_sha": "1",
		"body": "b", "screenshot": "no", "url": "https://x.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.Subject, "\u2068أحمد\u2069") || !strings.Contains(f.Text, "\u2068أحمد\u2069") || !strings.Contains(f.HTML, "<title>Retour de \u2068أحمد\u2069</title>") {
		t.Errorf("feedback:\n%s\n%s\n%s", f.Subject, f.Text, f.HTML)
	}
}

// Name picks the version the email's language shows.
func TestName(t *testing.T) {
	ar := "أحمد"
	for _, c := range []struct {
		arabic *string
		locale string
		want   string
	}{{&ar, "ar", ar}, {&ar, "ar-MA", ar}, {&ar, "fr", "Ahmed"}, {&ar, "", "Ahmed"}, {nil, "ar", "Ahmed"}} {
		if got := Name("Ahmed", c.arabic, c.locale); got != c.want {
			t.Errorf("Name(%v, %q) = %q", c.arabic, c.locale, got)
		}
	}
}
